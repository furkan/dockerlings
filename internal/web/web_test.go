package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/furkan/dockerlings/internal/exercises"
)

// fakeRepo makes a repository with one exercise "x" whose check runs body,
// and moves into it: the server reads exercises and progress from the
// current directory.
func fakeRepo(t *testing.T, body string) *Server {
	t.Helper()
	lib, err := os.ReadFile("../../exercises/checker_lib.sh")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "exercises", "x")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(root, "exercises", "checker_lib.sh"), lib, 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "check.sh"), []byte("#!/usr/bin/env bash\nset -euo pipefail\nsource ../checker_lib.sh\n"+body), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("Directory: exercises/x\n\nRun `my-web`.\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "hint.md"), []byte("Use `docker run`.\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM busybox\n"), 0o644))
	t.Chdir(root)
	return New([]exercises.Exercise{{ID: "x", Title: "X", Track: "core"}})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestGuard(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()

	get := func(host string) int {
		req, _ := http.NewRequest("GET", srv.URL+"/api/course", nil)
		req.Host = host
		res, err := http.DefaultClient.Do(req)
		must(t, err)
		res.Body.Close()
		return res.StatusCode
	}
	if code := get("localhost:4280"); code != 200 {
		t.Errorf("localhost: got %d", code)
	}
	if code := get("evil.example:4280"); code != 403 {
		t.Errorf("another host name (DNS rebinding) must be refused, got %d", code)
	}

	t.Setenv(envCodespaces, "true")
	t.Setenv(envCodespaceName, "my-codespace")
	t.Setenv(envForwardingDomain, "app.github.dev")
	if code := get("my-codespace-4280.app.github.dev"); code != 200 {
		t.Errorf("this codespace's forwarded address: got %d", code)
	}
	if code := get("evil.example:4280"); code != 403 {
		t.Errorf("in a codespace, another host name must still be refused, got %d", code)
	}

	res, err := http.Post(srv.URL+"/api/exercises/x/check", "text/plain", nil)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Errorf("a POST without %s (CSRF) must be refused, got %d", csrfHeader, res.StatusCode)
	}
}

func TestExerciseDropsDirectoryLine(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, "").Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/exercises/x")
	must(t, err)
	defer res.Body.Close()
	var ex struct {
		PromptHTML string `json:"prompt_html"`
	}
	must(t, json.NewDecoder(res.Body).Decode(&ex))
	if strings.Contains(ex.PromptHTML, "Directory:") || !strings.Contains(ex.PromptHTML, "<code>my-web</code>") {
		t.Fatalf("prompt_html = %q", ex.PromptHTML)
	}
}

// sse reads a text/event-stream body into (event, data) pairs.
func sse(t *testing.T, res *http.Response) (events []string, data []map[string]any) {
	t.Helper()
	sc := bufio.NewScanner(res.Body)
	var event string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			must(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &d))
			events, data = append(events, event), append(data, d)
		}
	}
	return events, data
}

func TestCheckStreamsAndSavesProgress(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, `log_info "Looking"; log_success "Fine ✅"`).Handler())
	defer srv.Close()

	req, _ := http.NewRequest("POST", srv.URL+"/api/exercises/x/check", nil)
	req.Header.Set(csrfHeader, "1")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	events, data := sse(t, res)

	var steps []string
	var output string
	for i, e := range events {
		switch e {
		case "event":
			steps = append(steps, data[i]["type"].(string)+":"+data[i]["message"].(string))
		case "output":
			output += data[i]["text"].(string)
		}
	}
	if strings.Join(steps, ",") != "info:Looking,pass:Fine ✅" {
		t.Errorf("steps = %v", steps)
	}
	if !strings.Contains(output, "Fine ✅") {
		t.Errorf("output lost a line or split a character: %q", output)
	}
	if last := events[len(events)-1]; last != "result" || data[len(data)-1]["passed"] != true {
		t.Fatalf("last event = %s %v, want a passed result", last, data[len(data)-1])
	}
	saved, err := os.ReadFile(filepath.Join(".dockerlings", "progress.json"))
	if err != nil || !strings.Contains(string(saved), `"x"`) {
		t.Fatalf("progress not saved: %s %v", saved, err)
	}
}

func TestLearnerFilesHideExerciseFiles(t *testing.T) {
	fakeRepo(t, "")
	var paths []string
	for _, f := range learnerFiles(filepath.Join("exercises", "x")) {
		paths = append(paths, f.Path)
	}
	if strings.Join(paths, ",") != "Dockerfile" {
		t.Fatalf("files = %v; check.sh, hint.md and prompt.md must stay hidden", paths)
	}
}

const inspectFixture = `[
 {"Id":"aaaaaaaaaaaaaaaa","Name":"/my-web","Config":{"Image":"nginx:1.27","Labels":{}},
  "State":{"Status":"running","ExitCode":0,"StartedAt":"2026-01-01T00:00:00Z","FinishedAt":"0001-01-01T00:00:00Z"},
  "NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8080"},{"HostIp":"::","HostPort":"8080"}],"443/tcp":null},
   "Networks":{"web-net":{}}},
  "Mounts":[{"Type":"volume","Name":"webdata","Destination":"/data","RW":true}]},
 {"Id":"bbbbbbbbbbbbbbbb","Name":"/quirky_turing","Config":{"Image":"docker.io/library/nginx:latest","Labels":{}},
  "State":{"Status":"exited","ExitCode":1},"NetworkSettings":{"Networks":{"bridge":{}}},"Mounts":[]},
 {"Id":"eeeeeeeeeeeeeeee","Name":"/my-nginx","Config":{"Image":"nginx","Labels":{}},
  "State":{"Status":"running"},"NetworkSettings":{"Networks":{"bridge":{}}},"Mounts":[]},
 {"Id":"cccccccccccccccc","Name":"/shop-redis-1","Config":{"Image":"nginx","Labels":{"com.docker.compose.project":"shop","com.docker.compose.service":"redis"}},
  "State":{"Status":"running"},"NetworkSettings":{"Networks":{"shop_default":{}}},"Mounts":[]},
 {"Id":"dddddddddddddddd","Name":"/x-cache-1","Config":{"Image":"redis","Labels":{"com.docker.compose.project":"x","com.docker.compose.service":"cache"}},
  "State":{"Status":"running"},"NetworkSettings":{"Networks":{"x_default":{}}},"Mounts":[]}
]`

func TestSnapshotParsingAndRelevance(t *testing.T) {
	snap := Snapshot{
		Containers: parseContainers([]byte(inspectFixture)),
		Networks:   parseNetworks([]byte(`{"Name":"bridge","Driver":"bridge","Labels":""}` + "\n" + `{"Name":"web-net","Driver":"bridge","Labels":""}` + "\n" + `{"Name":"shop_default","Driver":"bridge","Labels":"com.docker.compose.project=shop"}` + "\n" + `{"Name":"x_default","Driver":"bridge","Labels":"com.docker.compose.project=x"}`)),
		Volumes:    parseVolumes([]byte(`{"Name":"webdata","Driver":"local","Labels":""}` + "\n" + `{"Name":"` + strings.Repeat("f", 64) + `","Driver":"local","Labels":""}`)),
	}
	byName := map[string]Container{}
	for _, c := range snap.Containers {
		byName[c.Name] = c
	}
	web := byName["my-web"]
	if web.Name != "my-web" || len(web.Ports) != 1 || web.Ports[0].HostPort != "8080" || web.Ports[0].ContainerPort != "80" {
		t.Errorf("ports: IPv4 and IPv6 bindings of one port must merge: %+v", web.Ports)
	}
	if len(web.Exposed) != 1 || web.Exposed[0] != "443/tcp" {
		t.Errorf("exposed = %v", web.Exposed)
	}
	vol := map[string]Volume{}
	for _, v := range snap.Volumes {
		vol[v.Name] = v
	}
	if !vol[strings.Repeat("f", 64)].Anonymous || vol["webdata"].Anonymous {
		t.Errorf("anonymous volumes: %+v", snap.Volumes)
	}
	if web.StartedAt == "" || byName["quirky_turing"].FinishedAt != "" {
		t.Errorf("timestamps: %+v %+v", web, byName["quirky_turing"])
	}

	// Exercise "x" names my-web and nginx (an unnamed nginx container
	// counts), and owns Compose project "x". Neither shop's nginx nor a
	// my-nginx named in another exercise counts.
	snap.markRelevant("x", map[string]bool{"my-web": true, "nginx": true})
	got := map[string]bool{}
	for _, c := range snap.Containers {
		got[c.Name] = c.Relevant
	}
	want := map[string]bool{"my-web": true, "quirky_turing": true, "my-nginx": false, "shop-redis-1": false, "x-cache-1": true}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("container %s relevant = %v, want %v", name, got[name], w)
		}
	}
	for _, n := range snap.Networks {
		w := n.Name == "web-net" || n.Name == "x_default" || n.Name == "bridge" // bridge: quirky_turing uses it
		if n.Relevant != w {
			t.Errorf("network %s relevant = %v, want %v", n.Name, n.Relevant, w)
		}
	}
	for _, v := range snap.Volumes {
		vol[v.Name] = v
	}
	if !vol["webdata"].Relevant {
		t.Error("webdata is mounted by a relevant container")
	}
}

func TestImageRepo(t *testing.T) {
	for in, want := range map[string]string{
		"nginx": "nginx", "nginx:1.27": "nginx", "docker.io/library/nginx:latest": "nginx",
		"localhost:5000/team/app:v1": "app", "postgres@sha256:abc": "postgres",
	} {
		if got := imageRepo(in); got != want {
			t.Errorf("imageRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLearnerFilesKeepComposeAndSkipSpecialFiles(t *testing.T) {
	fakeRepo(t, "")
	dir := filepath.Join("exercises", "x")
	must(t, os.MkdirAll(filepath.Join(dir, "app"), 0o755))
	for i := range maxFileCount + 5 {
		must(t, os.WriteFile(filepath.Join(dir, "app", fmt.Sprintf("f%02d.txt", i)), []byte("x"), 0o644))
	}
	must(t, os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: {}\n"), 0o644))
	big := filepath.Join(t.TempDir(), "big")
	must(t, os.WriteFile(big, make([]byte, maxFileSize*2), 0o644))
	must(t, os.Symlink(big, filepath.Join(dir, "a-link")))

	files := learnerFiles(dir)
	if len(files) != maxFileCount {
		t.Fatalf("got %d files, want the cap of %d", len(files), maxFileCount)
	}
	got := map[string]File{}
	for _, f := range files {
		got[f.Path] = f
	}
	if _, ok := got["compose.yaml"]; !ok {
		t.Error("the cap dropped compose.yaml")
	}
	if l, ok := got["a-link"]; ok && (l.Content != "" || l.Note == "") {
		t.Errorf("a symlink was read: %+v", l.Note)
	}
}

func TestCheckRefusedWhileAnotherRuns(t *testing.T) {
	srv := httptest.NewServer(fakeRepo(t, `log_success "ran"`).Handler())
	defer srv.Close()
	// Another dockerlings process (this one stands in) holds the check lock.
	must(t, os.WriteFile(filepath.Join("exercises", ".check.lock"), []byte(strconv.Itoa(os.Getpid())), 0o644))

	req, _ := http.NewRequest("POST", srv.URL+"/api/exercises/x/check", nil)
	req.Header.Set(csrfHeader, "1")
	res, err := http.DefaultClient.Do(req)
	must(t, err)
	defer res.Body.Close()
	events, data := sse(t, res)
	last := len(events) - 1
	if last < 0 || events[last] != "error" || !strings.Contains(data[last]["error"].(string), "another check is running") {
		t.Fatalf("events = %v %v, want an error naming the other check", events, data)
	}
}
