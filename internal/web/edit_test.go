package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// save posts one file save to srv and returns the status and the reply.
func save(t *testing.T, srv *httptest.Server, path, content, version string) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path, "content": content, "version": version})
	req, _ := http.NewRequest("POST", srv.URL+"/api/exercises/x/files", bytes.NewReader(body))
	req.Header.Set(csrfHeader, "1")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// listing returns the files GET /files reports, by path, and the creatable names.
func listing(t *testing.T, srv *httptest.Server) (map[string]File, []string) {
	t.Helper()
	res, err := http.Get(srv.URL + "/api/exercises/x/files")
	must(t, err)
	defer res.Body.Close()
	var out struct {
		Files     []File
		Creatable []string
	}
	must(t, json.NewDecoder(res.Body).Decode(&out))
	files := map[string]File{}
	for _, f := range out.Files {
		files[f.Path] = f
	}
	return files, out.Creatable
}

func TestEditExistingFile(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	dir := filepath.Join("exercises", "x")

	files, _ := listing(t, srv)
	df := files["Dockerfile"]
	if !df.Editable || df.Version == "" {
		t.Fatalf("Dockerfile should be editable with a version: %+v", df)
	}
	code, out := save(t, srv, "Dockerfile", "FROM alpine\n", df.Version)
	if code != 200 || out["version"] == df.Version {
		t.Fatalf("save: %d %v", code, out)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "Dockerfile")); string(got) != "FROM alpine\n" {
		t.Fatalf("on disk: %q", got)
	}

	// The page still holds the old version: its next save must not overwrite.
	code, _ = save(t, srv, "Dockerfile", "FROM scratch\n", df.Version)
	if code != http.StatusConflict {
		t.Fatalf("stale save: got %d, want 409", code)
	}
}

func TestEditRefusals(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	dir := filepath.Join("exercises", "x")
	must(t, os.WriteFile(filepath.Join(dir, "logs.txt"), []byte("from docker logs\n"), 0o644))
	files, _ := listing(t, srv)
	if files["logs.txt"].Editable {
		t.Error("logs.txt is command output: it must not be editable")
	}

	outside := filepath.Join(t.TempDir(), "secret.py")
	must(t, os.WriteFile(outside, []byte("x"), 0o644))
	must(t, os.Symlink(outside, filepath.Join(dir, "link.py")))
	must(t, os.Symlink(filepath.Dir(outside), filepath.Join(dir, "away")))

	for _, c := range []struct {
		path, version string
		want          int
	}{
		// Only paths the listing offers can be saved, so none of these
		// reaches a file.
		{"../../dockerlings.toml", "", 403},
		{"/etc/passwd", "", 403},
		{"app/../Dockerfile", "", 403},
		{`app\x.py`, "", 403},
		{"away/secret.py", "", 403}, // through a symlinked directory
		{"Check.sh", "", 403},       // check.sh on macOS and Windows, which ignore case
		{"DOCKERFILE", "", 403},     // the same, for an existing file
		{"link.py", "", 403},        // a symlink
		{"check.sh", "", 403},       // the exercise's own
		{"logs.txt", files["logs.txt"].Version, 403},
		{"compose.yaml", "", 403},       // not offered: the checks want docker-compose.yml
		{"docker-compose.yml", "", 403}, // creatable, but this exercise never names it
		{"Dockerfile", "", 409},         // create, but it exists
		{"gone.py", "abc", 409},         // edit, but it does not exist
	} {
		if code, out := save(t, srv, c.path, "x\n", c.version); code != c.want {
			t.Errorf("%s: got %d %v, want %d", c.path, code, out, c.want)
		}
	}
	if got, _ := os.ReadFile(outside); string(got) != "x" {
		t.Fatal("a save went through a symlink")
	}

	big := strings.Repeat("x", maxFileSize+1)
	if code, _ := save(t, srv, "Dockerfile", big, files["Dockerfile"].Version); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too large: got %d", code)
	}
}

func TestCreateNamedFile(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	dir := filepath.Join("exercises", "x")
	must(t, os.Remove(filepath.Join(dir, "Dockerfile")))
	// The prompt names a Dockerfile (fakeRepo writes "Run `my-web`."), so add it.
	must(t, os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("Write a `Dockerfile`.\n"), 0o644))

	_, creatable := listing(t, srv)
	if strings.Join(creatable, ",") != "Dockerfile" {
		t.Fatalf("creatable = %v, want only Dockerfile", creatable)
	}
	if code, out := save(t, srv, "Dockerfile", "FROM busybox\n", ""); code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	if _, creatable = listing(t, srv); len(creatable) != 0 {
		t.Fatalf("Dockerfile exists now, creatable = %v", creatable)
	}
}

func TestSaveKeepsModeAndLineEndings(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	dir := filepath.Join("exercises", "x")
	must(t, os.WriteFile(filepath.Join(dir, "run.sh"), []byte("#!/bin/sh\r\necho hi\r\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "app.py"), []byte("print(1)\r\n"), 0o644))
	files, _ := listing(t, srv)

	if code, out := save(t, srv, "run.sh", "#!/bin/sh\necho bye\n", files["run.sh"].Version); code != 200 {
		t.Fatalf("save run.sh: %d %v", code, out)
	}
	sh, _ := os.ReadFile(filepath.Join(dir, "run.sh"))
	if bytes.Contains(sh, []byte("\r")) {
		t.Errorf("a shell script must be saved with LF: %q", sh)
	}
	if info, _ := os.Stat(filepath.Join(dir, "run.sh")); runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("run.sh lost its executable bit: %v", info.Mode())
	}

	if code, out := save(t, srv, "app.py", "print(2)\n", files["app.py"].Version); code != 200 {
		t.Fatalf("save app.py: %d %v", code, out)
	}
	if py, _ := os.ReadFile(filepath.Join(dir, "app.py")); string(py) != "print(2)\r\n" {
		t.Errorf("app.py had CRLF and should keep it: %q", py)
	}
}

func TestSaveNeedsCSRFHeader(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	res, err := http.Post(srv.URL+"/api/exercises/x/files", "application/json", strings.NewReader(`{"path":"Dockerfile","content":"x"}`))
	must(t, err)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("a save without %s must be refused, got %d", csrfHeader, res.StatusCode)
	}
}

// core-13 names app/Dockerfile, which it has: a root Dockerfile is not
// offered, since Compose would never read it.
func TestCreatableSkipsNamesThatExistDeeper(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	dir := filepath.Join("exercises", "x")
	must(t, os.Remove(filepath.Join(dir, "Dockerfile")))
	must(t, os.MkdirAll(filepath.Join(dir, "app"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "app", "Dockerfile"), []byte("FROM python\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("Use the `Dockerfile` in `app/`.\n"), 0o644))

	if _, creatable := listing(t, srv); len(creatable) != 0 {
		t.Fatalf("creatable = %v, want none: app/Dockerfile exists", creatable)
	}
	if code, _ := save(t, srv, "Dockerfile", "FROM busybox\n", ""); code != http.StatusForbidden {
		t.Fatalf("creating a root Dockerfile: got %d, want 403", code)
	}
}
