// Package web serves the browser UI: the same exercises, checks and progress
// as the TUI, plus a live view of the learner's containers, networks and
// volumes.
//
// The server runs Docker commands and reads files on the learner's machine,
// so it listens on localhost only, answers only requests addressed to
// localhost (against DNS rebinding), and accepts POSTs only with a custom
// header, which a page on another origin cannot send (against CSRF).
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"regexp"
	"runtime"
	"sync"

	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/progress"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed static
var staticFiles embed.FS

var directoryLine = regexp.MustCompile(`^<p>Directory: [^<]*</p>\n?`)

// csrfHeader must be on every POST. Browsers only let a page set a custom
// header on a request to its own origin (or after a CORS preflight, which
// this server never approves).
const csrfHeader = "X-Dockerlings"

// Server is the web UI's HTTP handler. Exercises are loaded once; progress is
// read from disk on each request, so the CLI and TUI can run alongside.
type Server struct {
	exercises []exercises.Exercise
	markdown  goldmark.Markdown

	mu         sync.Mutex
	lastResult map[string]*course.Result // by exercise id, for the assistant bundle

	saveMu sync.Mutex // see handleSaveFile
}

// New returns a server for the given exercises. It reads exercise files and
// progress relative to the current directory, which must be the repository
// root.
func New(exs []exercises.Exercise) *Server {
	return &Server{
		exercises:  exs,
		markdown:   goldmark.New(goldmark.WithExtensions(extension.GFM)), // raw HTML stays escaped
		lastResult: map[string]*course.Result{},
	}
}

// Handler returns the HTTP handler with all routes.
func (s *Server) Handler() http.Handler {
	static, _ := fs.Sub(staticFiles, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/course", s.handleCourse)
	mux.HandleFunc("GET /api/exercises/{id}", s.handleExercise)
	mux.HandleFunc("GET /api/exercises/{id}/hint", s.handleHint)
	mux.HandleFunc("GET /api/exercises/{id}/files", s.handleFiles)
	mux.HandleFunc("POST /api/exercises/{id}/files", s.handleSaveFile)
	mux.HandleFunc("GET /api/exercises/{id}/assistant", s.handleAssistant)
	mux.HandleFunc("POST /api/exercises/{id}/check", s.handleCheck)
	mux.HandleFunc("GET /api/docker", s.handleDocker)
	return guard(mux)
}

// guard rejects requests that did not come from the UI on this machine.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" && host != "[::1]" && host != "::1" {
			http.Error(w, "dockerlings only answers on localhost", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(csrfHeader) != "1" {
			http.Error(w, "missing "+csrfHeader+" header", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// course returns the exercises with the progress as it is on disk now.
func (s *Server) course() (*course.Course, error) {
	prog, err := progress.Load()
	if err != nil {
		return nil, err
	}
	return course.New(s.exercises, prog), nil
}

// exercise resolves the {id} path value, writing the error response if it
// fails.
func (s *Server) exercise(w http.ResponseWriter, r *http.Request) (*course.Course, exercises.Exercise, bool) {
	c, err := s.course()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return nil, exercises.Exercise{}, false
	}
	ex, err := c.Find(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return nil, exercises.Exercise{}, false
	}
	return c, ex, true
}

type exerciseJSON struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Track     string       `json:"track"`
	DependsOn string       `json:"depends_on,omitempty"`
	State     course.State `json:"state"`
	Dir       string       `json:"dir"`
}

func toJSON(c *course.Course, ex exercises.Exercise) exerciseJSON {
	return exerciseJSON{ex.ID, ex.Title, ex.Track, ex.DependsOn, c.State(ex), course.Dir(ex)}
}

func (s *Server) handleCourse(w http.ResponseWriter, r *http.Request) {
	c, err := s.course()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := struct {
		Current   *string        `json:"current"`
		Done      int            `json:"done"`
		Total     int            `json:"total"`
		Exercises []exerciseJSON `json:"exercises"`
	}{Total: len(c.Exercises), Exercises: []exerciseJSON{}}
	if i, ok := c.CurrentIndex(); ok {
		out.Current = &c.Exercises[i].ID
	}
	for _, ex := range c.Exercises {
		if c.State(ex) == course.StateDone {
			out.Done++
		}
		out.Exercises = append(out.Exercises, toJSON(c, ex))
	}
	writeJSON(w, out)
}

func (s *Server) handleExercise(w http.ResponseWriter, r *http.Request) {
	c, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	html, err := s.renderFile(ex, "prompt.md")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// Prompts open with "Directory: exercises/<id>" for the TUI; the page
	// shows the directory above them already.
	html = directoryLine.ReplaceAllString(html, "")
	writeJSON(w, struct {
		exerciseJSON
		PromptHTML string `json:"prompt_html"`
	}{toJSON(c, ex), html})
}

func (s *Server) handleHint(w http.ResponseWriter, r *http.Request) {
	_, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	html, err := s.renderFile(ex, "hint.md")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, map[string]string{"hint_html": html})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	_, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	dir := course.Dir(ex)
	writeJSON(w, map[string]any{"dir": dir, "files": learnerFiles(dir), "creatable": creatable(dir)})
}

// handleSaveFile saves one exercise file from the browser:
//
//	{"path": "Dockerfile", "content": "...", "version": "<from the listing>"}
//
// An empty version creates the file. It answers with the saved file, or 400
// (bad path or content), 403 (not on the allowlist), 409 (changed on disk
// since the page read it) or 413 (too large). See edit.go for the rules.
func (s *Server) handleSaveFile(w http.ResponseWriter, r *http.Request) {
	_, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	var req struct{ Path, Content, Version string }
	r.Body = http.MaxBytesReader(w, r.Body, 4*maxFileSize) // JSON escaping can double the size
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("the request is not a file to save"))
		return
	}

	// One save at a time: its version check and write must not interleave
	// with another tab's.
	s.saveMu.Lock()
	f, err := saveFile(course.Dir(ex), req.Path, req.Content, req.Version)
	s.saveMu.Unlock()
	switch {
	case err == nil:
		writeJSON(w, f)
	case errors.Is(err, errBadPath), errors.Is(err, errBadContent):
		writeError(w, http.StatusBadRequest, err)
	case errors.Is(err, errNotEditable):
		writeError(w, http.StatusForbidden, err)
	case errors.Is(err, errConflict):
		writeError(w, http.StatusConflict, err)
	case errors.Is(err, errTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err)
	default:
		writeError(w, http.StatusInternalServerError, fmt.Errorf("could not save %s: %w", req.Path, err))
	}
}

func (s *Server) handleAssistant(w http.ResponseWriter, r *http.Request) {
	_, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	prompt, err := exercises.LoadFileContent(ex.ID, "prompt.md")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	files := learnerFiles(course.Dir(ex))
	snap := readSnapshot(r.Context())
	snap.markRelevant(ex.ID, exerciseNames(course.Dir(ex), files))
	s.mu.Lock()
	last := s.lastResult[ex.ID]
	s.mu.Unlock()
	writeJSON(w, map[string]string{"text": assistantPrompt(ex, prompt, files, last, snap)})
}

func (s *Server) handleDocker(w http.ResponseWriter, r *http.Request) {
	snap := readSnapshot(r.Context())
	if id := r.URL.Query().Get("exercise"); id != "" {
		for _, ex := range s.exercises {
			if ex.ID == id {
				dir := course.Dir(ex)
				snap.markRelevant(ex.ID, exerciseNames(dir, learnerFiles(dir)))
			}
		}
	}
	writeJSON(w, snap)
}

// handleCheck runs the check and streams it as server-sent events:
//
//	output  {"text": "..."}             check output, whole lines
//	event   {"type","message","hint"}   a step, as checker_lib.sh reports it
//	result  {"passed", "failure", "next", "next_title"}
//	error   {"error": "..."}            the check could not run, or another runs
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	c, ex, ok := s.exercise(w, r)
	if !ok {
		return
	}
	if c.State(ex) == course.StateLocked {
		writeError(w, http.StatusConflict, fmt.Errorf("%s is locked: finish %s first", ex.ID, ex.DependsOn))
		return
	}

	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	send := func(event string, v any) {
		data, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		if flusher != nil {
			flusher.Flush()
		}
	}

	out := &lineWriter{emit: func(text string) { send("output", map[string]string{"text": text}) }}
	// Closing the tab cancels the check, which then cleans up. Windows can
	// only kill a cancelled check, skipping its cleanup, so there the check
	// runs to its end instead.
	ctx := r.Context()
	if runtime.GOOS == "windows" {
		ctx = context.WithoutCancel(ctx)
	}
	// One check at a time, across processes: course.Run returns ErrBusy.
	res, err := c.Check(ctx, ex, out, func(ev course.Event) { send("event", ev) })
	out.Flush()
	if err != nil {
		send("error", map[string]string{"error": err.Error()})
		return
	}

	s.mu.Lock()
	s.lastResult[ex.ID] = res
	s.mu.Unlock()

	result := map[string]any{"passed": res.Passed, "failure": res.Failure}
	if i, ok := c.CurrentIndex(); ok && res.Passed {
		result["next"], result["next_title"] = c.Exercises[i].ID, c.Exercises[i].Title
	}
	send("result", result)
}

// lineWriter passes on whole lines, so a multi-byte character (the checker's
// ✅) is never split between two events.
type lineWriter struct {
	buf  bytes.Buffer
	emit func(string)
}

func (l *lineWriter) Write(p []byte) (int, error) {
	l.buf.Write(p)
	if i := bytes.LastIndexByte(l.buf.Bytes(), '\n'); i >= 0 {
		l.emit(string(l.buf.Next(i + 1)))
	}
	return len(p), nil
}

// Flush passes on a last line without a newline.
func (l *lineWriter) Flush() {
	if l.buf.Len() > 0 {
		l.emit(l.buf.String())
		l.buf.Reset()
	}
}

func (s *Server) renderFile(ex exercises.Exercise, name string) (string, error) {
	text, err := exercises.LoadFileContent(ex.ID, name)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := s.markdown.Convert([]byte(text), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
