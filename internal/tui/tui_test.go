package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/exercises"
	"github.com/furkan/dockerlings/internal/progress"
)

var sizes = []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 120, Height: 40}, {Width: 160, Height: 50}}

// repoRoot is resolved once: tests start in this package's directory, and the
// app reads dockerlings.toml and exercises/ from the current directory.
var repoRoot, _ = filepath.Abs("../..")

// newTestModel loads the real exercises from the repo root and sizes the model.
func newTestModel(t *testing.T, size tea.WindowSizeMsg) model {
	t.Helper()
	t.Chdir(repoRoot)
	cfg, err := exercises.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(course.New(cfg.Exercises, &progress.Progress{}))
	updated, _ := m.Update(size)
	return updated.(model)
}

// Every prompt, hint and check output must fit the pane: the viewport cuts
// longer lines, which silently drops words from the instructions.
func TestPagesFitViewport(t *testing.T) {
	longOutput := "❌ Failed: " + strings.Repeat("word ", 60)
	for _, size := range sizes {
		m := newTestModel(t, size)
		for i, ex := range m.course.Exercises {
			m.cursor = i
			m.checkOutput = longOutput
			for _, p := range []page{pagePrompt, pageHint, pageOutput} {
				m.page = p
				content, err := m.pageContent()
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(content, "\n") {
					if w := lipgloss.Width(line); w > m.viewport.Width {
						t.Errorf("%dx%d %s page %d: line is %d wide, viewport is %d: %q",
							size.Width, size.Height, ex.ID, p, w, m.viewport.Width, line)
					}
				}
			}
		}
	}
}

// The whole screen must fit the terminal, or the frame scrolls or wraps,
// and both panes must end on the same row.
func TestViewFitsTerminal(t *testing.T) {
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			m := newTestModel(t, size)
			view := m.View()
			if w := lipgloss.Width(view); w > size.Width {
				t.Errorf("view is %d columns wide", w)
			}
			if h := lipgloss.Height(view); h > size.Height {
				t.Errorf("view is %d rows tall", h)
			}

			paneHeight := m.calculatePaneHeight()
			left := m.renderLeftPane(paneHeight, m.calculateListPaneWidth())
			right := m.renderRightPane(paneHeight, m.viewport.Width+paneHPadding)
			if lh, rh := lipgloss.Height(left), lipgloss.Height(right); lh != rh {
				t.Errorf("list pane is %d rows, content pane is %d rows", lh, rh)
			}
		})
	}
}

// Resizing re-wraps whatever is showing and leaves the status line alone.
func TestResizeRewrapsPageAndKeepsStatus(t *testing.T) {
	for _, show := range []func(*model){(*model).loadPrompt, (*model).loadHint} {
		m := newTestModel(t, sizes[2])
		show(&m)
		shown := m.page
		m.statusMessage = "Correct! Exercise complete."

		updated, _ := m.Update(sizes[0])
		m = updated.(model)

		if m.page != shown {
			t.Errorf("page = %d after resize, want %d", m.page, shown)
		}
		if m.statusMessage != "Correct! Exercise complete." {
			t.Errorf("page %d: status = %q after resize", shown, m.statusMessage)
		}
		want, _ := m.pageContent()
		if got := m.viewport.TotalLineCount(); got != strings.Count(want, "\n")+1 {
			t.Errorf("page %d: viewport has %d lines after resize, re-wrapped page has %d",
				shown, got, strings.Count(want, "\n")+1)
		}
	}
}

// Moving down the list must open the next page at its first line.
func TestMoveDownStartsAtTop(t *testing.T) {
	m := newTestModel(t, sizes[0])
	for range m.course.Exercises {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		m = updated.(model)
		if m.viewport.YOffset != 0 {
			t.Fatalf("%s opened scrolled to line %d", m.course.Exercises[m.cursor].ID, m.viewport.YOffset)
		}
	}
}

// Quitting during a check stops it and waits for its cleanup; a second q
// quits at once.
func TestQuitDuringCheckWaitsForCleanup(t *testing.T) {
	m := newTestModel(t, sizes[0])
	stopped := false
	m.isChecking = true
	m.stopCheck = func() { stopped = true }

	q := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}
	next, cmd := m.Update(q)
	m = next.(model)
	if !stopped || !m.quitting {
		t.Fatal("q during a check must stop the check")
	}
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Fatal("q during a check must wait for its cleanup")
		}
	}

	_, cmd = m.Update(checkResultMsg{id: "core-01"})
	if cmd == nil {
		t.Fatal("the check's end must quit")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Fatal("the check's end must quit")
	}
}
