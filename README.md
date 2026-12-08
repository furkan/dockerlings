# Dockerlings

Learn Docker by doing. Fifteen hands-on exercises take you from your first container to multi-stage builds, and a script checks each one.

> Need help with Docker? I help teams containerize applications, improve CI/CD pipelines and fix Docker deployments. Write to furkanaldemir@gmail.com.

[![Dockerlings in the terminal](docs/demo.gif)](https://asciinema.org/a/758902)

## Learn with your AI assistant

Paste this into Claude Code, Codex or another coding agent:

```text
Clone https://github.com/furkan/dockerlings and cd into it. Read AGENTS.md and
follow it. You are my Docker tutor, not my solver. Build the CLI as it describes,
run `bin/dockerlings list`, and start me on the current exercise.
```

The assistant asks questions, reads your containers and runs the checks. It shows a full solution only if you ask for one. Say "review mode" to have it review your solution, or "pair mode" to have it write part of one.

## Learn on your own

You need [Go](https://go.dev/doc/install) and [Docker](https://docs.docker.com/engine/install/).

```bash
git clone https://github.com/furkan/dockerlings.git
cd dockerlings
go build -o bin/dockerlings$(go env GOEXE) ./cmd/dockerlings
./bin/dockerlings$(go env GOEXE) watch   # in the terminal
./bin/dockerlings$(go env GOEXE) serve   # or in the browser
```

In the terminal, use the up and down arrow keys to pick an exercise, `c` to check it, `h` for a hint and `q` to quit. The browser version also shows your containers, networks and volumes as you create them, and can edit the exercise files.

Each action is also a plain command, and `--json` gives output a script can read:

```bash
./bin/dockerlings list            # exercises and your progress
./bin/dockerlings show core-01    # the instructions
./bin/dockerlings check core-01   # check your solution
./bin/dockerlings hint core-01    # a hint
```

On Windows, run these in Git Bash. The checks are bash scripts, and `bash` started from PowerShell or cmd may be WSL, which cannot read Windows paths.

## Exercises

| Exercises | You learn |
|---|---|
| core-01 to core-04 | Running containers, logs, exec and files |
| core-05 to core-07 | Dockerfiles: COPY, EXPOSE, ENV and LABEL |
| core-08 and core-09 | Volumes and bind mounts |
| core-10 and core-11 | Networks and published ports |
| core-12 to core-14 | Docker Compose with several services, volumes and networks |
| core-15 | Multi-stage builds |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).
