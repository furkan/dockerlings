# Contributing to Dockerlings

Notes for working on Dockerlings itself. `AGENTS.md` is not for this: it tells
a learner's AI assistant how to tutor them through the exercises.

## Build and test

```bash
go build -o bin/dockerlings$(go env GOEXE) ./cmd/dockerlings
go test ./...
exercises/run_shellcheck_all.sh
```

## Layout

- `dockerlings.toml`: the exercise list, in order, with `depends_on`.
- `exercises/<id>/`: `prompt.md`, `hint.md`, `check.sh` and starter files.
- `exercises/checker_lib.sh`: shared helpers for the check scripts.
- `internal/course`: the core with no UI. It holds exercise state and progress,
  and runs checks.
- `internal/tui`: the Bubble Tea UI (`dockerlings watch`).
- `internal/web`: the web UI (`dockerlings serve`).
- `cmd/dockerlings`: the CLI commands.

## Check scripts

- Start with `set -euo pipefail` and `source ../checker_lib.sh`.
- Report through `log_info`, `log_success` and `log_fail "message" "hint"`.
  Those calls also write the JSON events behind `check --json` and the web
  UI's step list (see the top of `checker_lib.sh`), so don't print a result
  with a bare `echo`.
- Add what the check creates to `CONTAINERS_TO_CLEAN`, `IMAGES_TO_CLEAN` or
  `NETWORKS_TO_CLEAN`; the cleanup trap removes them, and their anonymous
  volumes, when the check ends.
- A script that needs its own cleanup trap starts it with
  `log_cleanup "message"`: without it, a check whose reader went away (the TUI
  quit, the terminal closed) dies on its first write before removing anything.
- Only one check runs at a time, across every dockerlings process:
  `exercises/.check.lock` holds the running one's PID.
- The scripts must run on bash 3.2 (macOS), Linux and Git Bash on Windows.

## The web UI

- The HTTP server and the Docker live view are Go. The page is plain HTML, CSS
  and JS in `internal/web/static/`, embedded in the binary: no build step, no
  CDN, so it works offline.
- It runs Docker and reads local files, so the server answers only on
  localhost and only to requests addressed to localhost, and it needs an
  `X-Dockerlings: 1` header on POSTs. Keep all three.
- "Your files" can edit files, within an allowlist in `internal/web/edit.go`:
  existing Docker files and code, and a new `Dockerfile`,
  `docker-compose.yml` or `.dockerignore` when the exercise names it. Never
  the exercise's `check.sh`, `hint.md` or `prompt.md`, and no `.txt` but
  `requirements.txt`: checks read files like `logs.txt` as the output of a
  Docker command, and typing one in the
  browser would pass the check without running the command. A save carries
  the version it read and is refused if the file changed since.
- The design follows the Ink theme of [Hallmark](https://github.com/Nutlope/hallmark)
  for app screens; the stamp at the top of `style.css` records it. Colours go
  only through the tokens, labels are sentence case, rows are parted by
  hairline rules rather than cards, teal means "running" and nothing else,
  and nothing moves except to show state. To lint a change, clone Hallmark and
  run `node <hallmark>/skills/hallmark/scripts/sloplint.mjs internal/web/static --scope app`;
  keep it at 0 FAIL.

## Progress

Learner progress lives in `.dockerlings/progress.json` at the repository root
(every command moves there first). It is gitignored; never commit it.
