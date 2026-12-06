package web

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/furkan/dockerlings/internal/course"
	"github.com/furkan/dockerlings/internal/exercises"
)

const assistantOutputLines = 40

// assistantPrompt builds the text "Ask my assistant" copies: everything a
// chat assistant needs to help with the exercise, and a request to tutor
// rather than solve. It holds no hint, so the assistant follows the same
// escalation as AGENTS.md.
func assistantPrompt(ex exercises.Exercise, prompt string, files []File, last *course.Result, snap Snapshot) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	p("I'm learning Docker with Dockerlings, on exercise %s: %s.\n\n", ex.ID, ex.Title)
	p("Please act as my tutor. Help me find the problem myself with questions and pointers, ")
	p("and don't write the solution for me unless I ask for it. ")
	p("(If you can read the dockerlings repository, AGENTS.md has the full tutor rules.)\n\n")

	p("## The exercise\n\n%s\n\n", strings.TrimSpace(prompt))

	p("## My files (%s)\n\n", course.Dir(ex))
	if len(files) == 0 {
		p("There are no files in the exercise directory.\n\n")
	}
	for _, f := range files {
		if f.Note != "" {
			p("### %s\n\n(%s)\n\n", f.Path, f.Note)
			continue
		}
		fence := "```"
		for strings.Contains(f.Content, fence) {
			fence += "`"
		}
		p("### %s\n\n%s%s\n%s\n%s\n\n", f.Path, fence, f.Lang, strings.TrimRight(f.Content, "\n"), fence)
	}

	p("## My last check\n\n")
	switch {
	case last == nil:
		p("I haven't run the check in this session yet.\n\n")
	case last.Passed:
		p("It passed.\n\n")
	default:
		p("It failed: %s\n", last.Failure.Message)
		if last.Failure.Hint != "" {
			p("The checker's hint: %s\n", last.Failure.Hint)
		}
		p("\nWhat the check did:\n\n")
		for _, ev := range last.Events {
			mark := map[string]string{course.EventInfo: "-", course.EventPass: "- ✓", course.EventFail: "- ✗"}[ev.Type]
			p("%s %s\n", mark, ev.Message)
		}
		p("\nThe end of its output:\n\n```\n%s\n```\n\n", lastLines(ansi.Strip(last.Output), assistantOutputLines))
	}

	p("## My Docker right now\n\n")
	switch {
	case snap.Error != "":
		p("I couldn't read it: %s\n", snap.Error)
	default:
		listed := false
		for _, c := range snap.Containers {
			if !c.Relevant {
				continue
			}
			listed = true
			p("- container `%s` (image `%s`): %s", c.Name, c.Image, c.State)
			if c.State == "exited" {
				p(" with code %d", c.ExitCode)
			}
			for _, port := range c.Ports {
				p(", port %s → %s", port.HostPort, port.ContainerPort)
			}
			if len(c.Networks) > 0 {
				p(", networks: %s", strings.Join(c.Networks, ", "))
			}
			for _, m := range c.Mounts {
				src := m.Name
				if m.Type == "bind" {
					src = m.Source
				}
				p(", %s %s → %s", m.Type, src, m.Destination)
			}
			p("\n")
		}
		if !listed {
			p("No containers from this exercise exist.\n")
		}
		for _, n := range snap.Networks {
			if n.Relevant && !n.Builtin {
				p("- network `%s` (%s driver)\n", n.Name, n.Driver)
			}
		}
		for _, v := range snap.Volumes {
			if v.Relevant && !v.Anonymous {
				p("- volume `%s`\n", v.Name)
			}
		}
	}
	return b.String()
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
