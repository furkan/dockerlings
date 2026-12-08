package web

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxFileSize  = 64 * 1024 // larger files are listed but not shown
	maxFileCount = 40
	maxWalk      = 2000 // entries looked at, so a huge tree can't slow every poll
)

// File is one file in an exercise directory, as the learner has it now.
type File struct {
	Path    string `json:"path"` // relative to the exercise directory, with /
	Lang    string `json:"lang"` // code fence language, may be empty
	Content string `json:"content"`
	Note    string `json:"note,omitempty"` // why the content is missing
	// Version identifies the content (see fileVersion); a save sends it back.
	Version  string `json:"version,omitempty"`
	Editable bool   `json:"editable"` // the browser may edit it (see edit.go)
}

// hiddenFiles are the exercise's own files, not the learner's work. The hint
// stays out so "Your files" and the assistant bundle don't give it away.
var hiddenFiles = map[string]bool{"check.sh": true, "hint.md": true, "prompt.md": true}

var skippedDirs = map[string]bool{".git": true, "node_modules": true, "__pycache__": true, ".venv": true, "venv": true}

// learnerFiles lists the files in an exercise directory, except its own
// prompt, hint and check script.
func learnerFiles(dir string) []File {
	type entry struct {
		path, rel string
		d         fs.DirEntry
	}
	var entries []entry
	seen := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > maxWalk {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if path != dir && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if !hiddenFiles[rel] {
			entries = append(entries, entry{path, rel, d})
		}
		return nil
	})

	// Docker files first, then the cut, so it never drops compose.yaml.
	sort.SliceStable(entries, func(i, j int) bool { return fileRank(entries[i].rel) < fileRank(entries[j].rel) })
	if len(entries) > maxFileCount {
		entries = entries[:maxFileCount]
	}
	files := make([]File, 0, len(entries))
	for _, e := range entries {
		files = append(files, readFile(e.path, e.rel, e.d))
	}
	return files
}

// readFile reads one listed file, or says why it is not shown.
func readFile(path, rel string, d fs.DirEntry) File {
	f := File{Path: rel, Lang: fenceLang(rel)}
	// Regular files only: a symlink can point past the size limit, and
	// reading a named pipe blocks until something writes to it.
	if !d.Type().IsRegular() {
		f.Note = "not a regular file"
		return f
	}
	info, err := d.Info()
	switch {
	case err != nil:
		f.Note = "could not read this file"
	case info.Size() > maxFileSize:
		f.Note = "too large to show"
	default:
		data, err := os.ReadFile(path)
		if err != nil {
			f.Note = "could not read this file"
		} else if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			f.Note = "binary file"
		} else {
			f.Content = string(data)
			f.Version = fileVersion(data)
			f.Editable = isEditable(rel)
		}
	}
	return f
}

// fileRank puts the Docker files first: they are what the learner edits.
func fileRank(path string) int {
	if isDockerFile(path) {
		return 0
	}
	return 1
}

func isDockerFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return strings.HasPrefix(base, "dockerfile") || strings.HasSuffix(base, ".dockerfile") ||
		strings.HasPrefix(base, "compose.") || strings.HasPrefix(base, "docker-compose.")
}

func fenceLang(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.HasPrefix(base, "dockerfile") || strings.HasSuffix(base, ".dockerfile"):
		return "dockerfile"
	}
	switch filepath.Ext(base) {
	case ".yml", ".yaml":
		return "yaml"
	case ".py":
		return "python"
	case ".sh":
		return "bash"
	case ".html":
		return "html"
	case ".js":
		return "javascript"
	case ".json":
		return "json"
	case ".go":
		return "go"
	case ".md":
		return "markdown"
	case ".txt":
		return "text"
	}
	return ""
}

var (
	codeSpan = regexp.MustCompile("`([^`\n]+)`")
	nameWord = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9_.-]*`)
)

// exerciseNames collects the words that can name the exercise's containers,
// networks, volumes and images: everything in check.sh (it uses the exact
// names it verifies), code spans in the prompt and hint (prose words like
// "app" would match unrelated containers), and the learner's Docker files
// and scripts (files, from learnerFiles).
func exerciseNames(dir string, files []File) map[string]bool {
	names := map[string]bool{}
	add := func(text string) {
		for _, w := range nameWord.FindAllString(text, -1) {
			names[w] = true
			names[strings.TrimRight(w, ".")] = true // a name ending a sentence
		}
	}
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}

	add(read("check.sh"))
	for _, md := range []string{"prompt.md", "hint.md"} {
		for _, m := range codeSpan.FindAllStringSubmatch(read(md), -1) {
			add(m[1])
		}
	}
	for _, f := range files {
		if isDockerFile(f.Path) || strings.HasSuffix(f.Path, ".sh") {
			add(f.Content)
		}
	}
	return names
}
