package web

// Editing exercise files from the browser.
//
// The page may write only what the learner is meant to write by hand: Docker
// files and the exercise's code. Never the exercise's own check, hint and
// prompt, and never a file a check expects the learner to produce with a
// Docker command (core-03's logs.txt, core-04's container-info.txt): typing
// those in the browser would pass the check without learning the command.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// creatableFiles may be created at the exercise root, when the exercise's
// prompt or check names them. The checks expect docker-compose.yml, so
// compose.yaml is not offered.
var creatableFiles = []string{"Dockerfile", "docker-compose.yml", ".dockerignore"}

// Existing files may be edited when they are Docker files or code. Plain .txt
// files are out: those are what checks read as command output.
var (
	editableExt  = map[string]bool{".py": true, ".go": true, ".html": true, ".css": true, ".js": true, ".sh": true, ".json": true, ".yml": true, ".yaml": true, ".toml": true}
	editableName = map[string]bool{"requirements.txt": true, "go.mod": true, "go.sum": true, ".dockerignore": true}
)

var (
	errNotEditable = errors.New("this file can't be edited in the browser")
	errConflict    = errors.New("the file changed on disk after you opened it")
	errTooLarge    = fmt.Errorf("files over %d KB can't be saved here", maxFileSize/1024)
	errBadContent  = errors.New("only text can be saved")
)

// isEditable reports whether an existing file, by its path relative to the
// exercise directory (with /), may be edited.
func isEditable(rel string) bool {
	if hiddenFiles[rel] {
		return false
	}
	base := path.Base(rel)
	return isDockerFile(rel) || editableName[base] || editableExt[strings.ToLower(path.Ext(base))]
}

// fileVersion identifies a file's content, so a save can tell whether the
// file changed since the page read it. Content rather than modification time:
// two saves within one tick of a coarse clock would look the same.
func fileVersion(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// creatable lists the files the learner may still create in dir: the ones
// from creatableFiles that the exercise names and that it doesn't have yet,
// anywhere. core-13 names "app/Dockerfile": offering a root Dockerfile there
// would send the learner to a file Compose never reads. files is the
// directory's listing (learnerFiles). Names compare without case, as macOS
// and Windows do.
func creatable(dir string, files []File) []string {
	prompt, _ := os.ReadFile(filepath.Join(dir, "prompt.md"))
	check, _ := os.ReadFile(filepath.Join(dir, "check.sh"))
	out := []string{}
	for _, name := range creatableFiles {
		if slices.ContainsFunc(files, func(f File) bool { return strings.EqualFold(path.Base(f.Path), name) }) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
			continue // beyond the listing's cap
		}
		if bytes.Contains(prompt, []byte(name)) || bytes.Contains(check, []byte(name)) {
			out = append(out, name)
		}
	}
	return out
}

// saveFile writes content to rel in the exercise directory dir. version is
// the fileVersion the page read, or "" to create a new file. It refuses a
// file that changed since version. It keeps the file's mode
// (run-containers.sh stays executable) and its line endings, except that
// shell scripts always get LF: bash fails on CRLF.
//
// It saves only what the listing offers, matched by its exact path: an
// editable file from learnerFiles, or a name from creatable. The listing's
// names come from walking the directory, so no other spelling reaches a
// file: not Check.sh for check.sh on case-insensitive macOS and Windows, not
// a path through a symlinked folder or out of the exercise.
func saveFile(dir, rel, content, version string) (File, error) {
	files := learnerFiles(dir)
	i := slices.IndexFunc(files, func(f File) bool { return f.Path == rel })
	target := filepath.Join(dir, filepath.FromSlash(rel))
	mode := fs.FileMode(0o644)
	crlf := false
	switch {
	case i < 0 && version != "":
		return File{}, errConflict // gone since the page read it
	case i < 0 && !slices.Contains(creatable(dir, files), rel):
		return File{}, errNotEditable
	case i < 0:
		// a new file
	case !files[i].Editable:
		return File{}, errNotEditable
	case version != files[i].Version:
		return File{}, errConflict // also: create, but it exists now
	default:
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() {
			return File{}, errConflict // replaced since the walk
		}
		mode = info.Mode().Perm()
		crlf = strings.Contains(files[i].Content, "\r\n")
	}

	if len(content) > maxFileSize {
		return File{}, errTooLarge
	}
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return File{}, errBadContent
	}
	data := strings.ReplaceAll(content, "\r\n", "\n")
	if crlf && !strings.HasSuffix(rel, ".sh") {
		data = strings.ReplaceAll(data, "\n", "\r\n")
	}
	if err := writeAtomic(target, []byte(data), mode); err != nil {
		return File{}, err
	}
	return File{Path: rel, Lang: fenceLang(rel), Content: data, Version: fileVersion([]byte(data)), Editable: true}, nil
}

// writeAtomic replaces target through a temporary file in the same directory,
// so the learner's editor, a check or docker build never reads half a file.
func writeAtomic(target string, data []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// os.Chmod by name: File.Chmod is not supported on Windows.
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}
