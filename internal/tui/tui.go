// internal/tui/tui.go
package tui

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/exercises"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// ──────────────────────────────────────────────────────────────
//
//	Constants
//
// ──────────────────────────────────────────────────────────────
const (
	minPaneHeight      = 5
	minTermWidth       = 80
	minTermHeight      = 24
	markdownWordWrap   = 100
	defaultListWidth   = 30
	maxListWidth       = 50
	listWidthDivisor   = 6
	footerHeight       = 3
	footerRightPadding = 3
	borderOverhead     = 6  // Total padding and borders for both panes
	paneHPadding       = 4  // basePaneStyle padding: 2 left + 2 right
	paneVPadding       = 2  // basePaneStyle padding: 1 top + 1 bottom
	minContentWidth    = 20 // Minimum width for content pane
	symbolCompleted    = "✓"
	symbolLocked       = "x"
	symbolSelected     = ">"
	itemPrefixWidth    = 3 // widest list prefix: 1 padding + symbol + space
	readyMessage       = "Ready. Press (c) to check or (h) for a hint."
)

// ──────────────────────────────────────────────────────────────
//
//	Styles
//
// ──────────────────────────────────────────────────────────────
type styles struct {
	docStyle        lipgloss.Style
	basePaneStyle   lipgloss.Style
	listHeaderStyle lipgloss.Style
	listItemStyle   lipgloss.Style
	completedStyle  lipgloss.Style
	lockedStyle     lipgloss.Style
	selectedStyle   lipgloss.Style
	statusStyle     lipgloss.Style
	helpStyle       lipgloss.Style
	errorStyle      lipgloss.Style
}

func initStyles() styles {
	return styles{
		docStyle: lipgloss.NewStyle().PaddingLeft(1),
		basePaneStyle: lipgloss.NewStyle().
			Padding(1, 2).
			Border(lipgloss.RoundedBorder()).
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("63")),
		listHeaderStyle: lipgloss.NewStyle().
			Bold(true).
			Padding(0, 1).
			Background(lipgloss.Color("63")),
		listItemStyle:  lipgloss.NewStyle().PaddingLeft(2),
		completedStyle: lipgloss.NewStyle().PaddingLeft(1).Foreground(lipgloss.Color("78")),
		lockedStyle:    lipgloss.NewStyle().PaddingLeft(1).Foreground(lipgloss.Color("240")),
		selectedStyle:  lipgloss.NewStyle().PaddingLeft(1).Foreground(lipgloss.Color("226")),
		statusStyle: lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("237")),
		helpStyle: lipgloss.NewStyle().
			Padding(0, 1).
			Background(lipgloss.Color("240")),
		errorStyle: lipgloss.NewStyle().
			Foreground(lipgloss.Color("196")),
	}
}

var (
	markdownRenderer *glamour.TermRenderer
	appStyles        = initStyles()
)

// mdStyle is picked once, before the TUI owns the terminal: asking the
// terminal for its background later would race with key input.
var mdStyle = "dark"

func init() {
	if !lipgloss.HasDarkBackground() {
		mdStyle = "light"
	}
	setMarkdownWidth(markdownWordWrap)
}

// setMarkdownWidth makes the renderer wrap at the content pane's real width.
func setMarkdownWidth(width int) {
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(mdStyle),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		panic(fmt.Sprintf("Failed to initialize markdown renderer: %v", err))
	}
	markdownRenderer = r
}

// ──────────────────────────────────────────────────────────────
//
//	Messages
//
// ──────────────────────────────────────────────────────────────
// page is what the content pane is showing.
type page int

const (
	pagePrompt page = iota
	pageHint
	pageOutput // output of a failed check
)

type checkResultMsg struct {
	success bool
	id      string
	output  string
}

// ──────────────────────────────────────────────────────────────
//
//	Model
//
// ──────────────────────────────────────────────────────────────
type model struct {
	course        *course.Course
	spinner       spinner.Model
	viewport      viewport.Model
	cursor        int
	statusMessage string
	isChecking    bool
	stopCheck     context.CancelFunc // cancels the running check
	quitting      bool               // quit once the check has cleaned up
	page          page
	checkOutput   string // shown when page == pageOutput
	termWidth     int
	termHeight    int
}

// NewModel creates a new TUI model for the given course
func NewModel(c *course.Course) model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))

	vp := viewport.New(minTermWidth, minTermHeight)
	cursor, _ := c.CurrentIndex() // the first exercise when all are done

	m := model{
		course:        c,
		spinner:       s,
		viewport:      vp,
		cursor:        cursor,
		statusMessage: "Ready.",
		termWidth:     minTermWidth,
		termHeight:    minTermHeight,
	}
	m.loadPrompt()
	return m
}

// Init initializes the model
func (m model) Init() tea.Cmd {
	return nil
}

// ──────────────────────────────────────────────────────────────
//
//	Update
//
// ──────────────────────────────────────────────────────────────

// Update handles incoming messages and updates the model
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.handleWindowResize(msg)
		return m, nil

	case tea.KeyMsg:
		// Keys the app uses must not also reach the viewport, where
		// up/down/j/k would scroll the page that was just loaded.
		if handled, cmd := m.handleKeyPress(msg); handled {
			return m, cmd
		}

	case checkResultMsg:
		if m.quitting {
			return m, tea.Quit
		}
		m.handleCheckResult(msg)
	}

	// Update components
	cmds = append(cmds, m.updateComponents(msg)...)

	return m, tea.Batch(cmds...)
}

// handleWindowResize updates the model dimensions based on terminal size
func (m *model) handleWindowResize(msg tea.WindowSizeMsg) {
	m.termWidth, m.termHeight = msg.Width, msg.Height

	paneHeight := m.calculatePaneHeight()
	listPaneWidth := m.calculateListPaneWidth()

	// Account for all borders and padding. No floor here: flooring at
	// minTermWidth made an 80-column screen 85 columns wide.
	availableWidth := m.termWidth - borderOverhead

	// The viewport lives inside the pane's padding, so it is 4 narrower.
	rightPaneWidth := max(availableWidth-listPaneWidth, minContentWidth)
	m.viewport.Width = rightPaneWidth - paneHPadding
	m.viewport.Height = paneHeight

	// Re-render whatever is showing at the new width, keeping the status line.
	setMarkdownWidth(m.viewport.Width)
	m.renderPage()
}

// handleKeyPress processes keyboard input. It reports whether it used the
// key; unused keys (page up/down, space, ...) go on to scroll the viewport.
func (m *model) handleKeyPress(msg tea.KeyMsg) (bool, tea.Cmd) {
	key := msg.String()

	// Global controls. Quitting during a check first stops it, so it can
	// remove its containers; pressing again quits at once.
	if key == "ctrl+c" || key == "q" {
		if !m.isChecking || m.quitting {
			return true, tea.Quit
		}
		m.quitting = true
		m.stopCheck()
		m.statusMessage = "Stopping the check and cleaning up. Press q again to quit now."
		return true, nil
	}

	// Ignore input while checking
	if m.isChecking {
		return true, nil
	}

	// Any key leaves the hint or check-output view
	if m.page != pagePrompt {
		m.loadPrompt()
		return true, nil
	}

	switch key {
	case "up", "k":
		m.moveCursorUp()
	case "down", "j":
		m.moveCursorDown()
	case "h":
		m.loadHint()
	case "c":
		return true, m.checkExercise()
	default:
		return false, nil
	}
	return true, nil
}

// handleCheckResult processes the result of an exercise check
func (m *model) handleCheckResult(msg checkResultMsg) {
	m.isChecking = false
	if msg.success {
		m.statusMessage = "Correct! Exercise complete."
		if err := m.course.MarkDone(msg.id); err != nil {
			m.statusMessage = appStyles.errorStyle.Render("Passed, but saving progress failed: " + err.Error())
		}
	} else {
		// Show the checker's own explanation so the learner knows what to fix.
		m.checkOutput = msg.output
		m.showPage(pageOutput)
		m.statusMessage = appStyles.errorStyle.Render("Incorrect. Press any key to return to prompt.")
	}
}

// updateComponents updates viewport and spinner
func (m *model) updateComponents(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd

	// Update viewport
	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)

	// Update spinner when checking
	if m.isChecking {
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	return cmds
}

// ──────────────────────────────────────────────────────────────
//
//	View
//
// ──────────────────────────────────────────────────────────────

// View renders the TUI
func (m model) View() string {
	paneHeight := m.calculatePaneHeight()
	listPaneWidth := m.calculateListPaneWidth()

	rightPaneWidth := m.viewport.Width + paneHPadding

	leftPane := m.renderLeftPane(paneHeight, listPaneWidth)
	rightPane := m.renderRightPane(paneHeight, rightPaneWidth)
	footer := m.renderFooter(m.termWidth)

	panes := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
	final := lipgloss.JoinVertical(lipgloss.Left, panes, footer)

	return appStyles.docStyle.Render(final)
}

// renderLeftPane creates the exercise list pane
func (m model) renderLeftPane(height, width int) string {
	// One line per exercise: wrapped titles would push the list past the pane.
	titleWidth := width - paneHPadding - itemPrefixWidth
	content := lipgloss.JoinVertical(lipgloss.Left,
		appStyles.listHeaderStyle.Render("Exercises"),
		m.renderExerciseList(titleWidth),
	)

	return appStyles.basePaneStyle.
		Height(height + paneVPadding). // lipgloss Height includes padding
		Width(width).
		Render(content)
}

// renderRightPane creates the content pane
func (m model) renderRightPane(height, width int) string {
	return appStyles.basePaneStyle.
		Height(height + paneVPadding). // lipgloss Height includes padding
		Width(width).
		Render(m.viewport.View())
}

// renderFooter creates the status and help bar
func (m model) renderFooter(totalWidth int) string {
	helpTxt := appStyles.helpStyle.Render("(h)int │ (c)heck │ (q)uit")
	statusTxt := m.getStatusText()

	statusRendered := appStyles.statusStyle.Render(statusTxt)

	// Calculate spacer width based on actual rendered widths
	usedWidth := lipgloss.Width(statusRendered) + lipgloss.Width(helpTxt)
	spacerWidth := totalWidth - usedWidth - footerRightPadding
	if spacerWidth < 0 {
		spacerWidth = 0
	}

	return lipgloss.JoinHorizontal(lipgloss.Left,
		statusRendered,
		lipgloss.NewStyle().Width(spacerWidth).Render(""),
		helpTxt,
	)
}

// renderExerciseList builds the exercise list view
func (m model) renderExerciseList(titleWidth int) string {
	var builder strings.Builder

	for i, ex := range m.course.Exercises {
		if i > 0 {
			builder.WriteString("\n") // no trailing newline: it adds a blank row
		}
		builder.WriteString(m.formatExerciseItem(i, ex, ansi.Truncate(ex.Title, titleWidth, "…")))
	}

	return builder.String()
}

// formatExerciseItem formats a single exercise list item
func (m model) formatExerciseItem(index int, ex exercises.Exercise, title string) string {
	if index == m.cursor {
		return appStyles.selectedStyle.Render(symbolSelected + " " + title)
	}

	switch m.course.State(ex) {
	case course.StateDone:
		return appStyles.completedStyle.Render(symbolCompleted + " " + title)
	case course.StateLocked:
		return appStyles.lockedStyle.Render(symbolLocked + " " + title)
	default:
		return appStyles.listItemStyle.Render(title)
	}
}

// getStatusText returns the current status message with spinner if checking
func (m model) getStatusText() string {
	if m.isChecking {
		return m.spinner.View() + " " + m.statusMessage
	}
	return m.statusMessage
}

// ──────────────────────────────────────────────────────────────
//
//	Navigation & Actions
//
// ──────────────────────────────────────────────────────────────

// moveCursorUp moves the cursor up in the exercise list
func (m *model) moveCursorUp() {
	if m.cursor > 0 {
		m.cursor--
		m.loadPrompt()
	}
}

// moveCursorDown moves the cursor down in the exercise list
func (m *model) moveCursorDown() {
	if m.cursor < len(m.course.Exercises)-1 {
		m.cursor++
		m.loadPrompt()
	}
}

// checkExercise initiates the check process for the current exercise
func (m *model) checkExercise() tea.Cmd {
	cur := m.course.Exercises[m.cursor]

	if m.course.State(cur) == course.StateLocked {
		m.statusMessage = appStyles.errorStyle.Render("Complete previous exercise first.")
		return nil
	}

	m.isChecking = true
	m.statusMessage = fmt.Sprintf("Verifying '%s'...", cur.Title)
	ctx, cancel := context.WithCancel(context.Background())
	m.stopCheck = cancel

	return tea.Batch(m.runCheck(ctx), m.spinner.Tick)
}

// loadPrompt shows the selected exercise's prompt.
func (m *model) loadPrompt() {
	m.showPage(pagePrompt)
	m.statusMessage = readyMessage
}

// loadHint shows the selected exercise's hint.
func (m *model) loadHint() {
	m.showPage(pageHint)
	m.statusMessage = "Press any key to return to prompt."
}

// showPage switches the content pane and scrolls to where reading starts.
func (m *model) showPage(p page) {
	m.page = p
	m.renderPage()
	if p == pageOutput {
		m.viewport.GotoBottom() // the failure reason is at the end
	} else {
		m.viewport.GotoTop()
	}
}

// renderPage renders the current page at the viewport's width. It leaves the
// scroll position and status line alone, so it is safe to call on resize.
func (m *model) renderPage() {
	content, err := m.pageContent()
	if err != nil {
		content = appStyles.errorStyle.Render(err.Error())
	}
	m.viewport.SetContent(content)
}

// pageContent returns the current page, wrapped to the viewport width.
func (m model) pageContent() (string, error) {
	if m.page == pageOutput {
		return lipgloss.NewStyle().Width(m.viewport.Width).Render(m.checkOutput), nil
	}

	file, heading := "prompt.md", ""
	if m.page == pageHint {
		file, heading = "hint.md", "HINT\n\n"
	}

	text, err := exercises.LoadFileContent(m.course.Exercises[m.cursor].ID, file)
	if err != nil {
		return "", fmt.Errorf("error loading %s: %w", file, err)
	}
	rendered, err := markdownRenderer.Render(heading + text)
	if err != nil {
		return "", fmt.Errorf("error rendering markdown: %w", err)
	}
	return rendered, nil
}

// runCheck executes the exercise check script. It only runs the script: the
// progress is updated in Update, so the model is never changed from this
// goroutine.
func (m model) runCheck(ctx context.Context) tea.Cmd {
	cur := m.course.Exercises[m.cursor]
	return func() tea.Msg {
		res, err := course.Run(ctx, course.Dir(cur), io.Discard, nil)
		if err != nil {
			return checkResultMsg{success: false, id: cur.ID, output: err.Error()}
		}
		return checkResultMsg{success: res.Passed, id: cur.ID, output: res.Output}
	}
}

// ──────────────────────────────────────────────────────────────
//
//	Helper Functions
//
// ──────────────────────────────────────────────────────────────

// calculatePaneHeight returns the content height shared by both panes. It is
// never less than the exercise list (header + one line per exercise), so the
// two panes always end on the same row.
func (m model) calculatePaneHeight() int {
	height := m.termHeight - footerHeight - borderOverhead
	return max(height, minPaneHeight, len(m.course.Exercises)+1)
}

// calculateListPaneWidth returns the appropriate list pane width
func (m model) calculateListPaneWidth() int {
	width := m.termWidth / listWidthDivisor
	// Ensure list pane doesn't exceed reasonable bounds
	if width < defaultListWidth {
		return defaultListWidth
	}
	// Cap at maxListWidth to leave room for content pane
	if width > maxListWidth {
		return maxListWidth
	}
	return width
}
