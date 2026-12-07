# Dockerlings
**Learn Docker by doing – the fun, interactive way**

> Need help with Docker?
> 
> I help teams containerize applications, improve development environments and CI/CD pipelines, and troubleshoot Docker deployments.
Available for consulting and training → furkanaldemir@gmail.com

---

[![asciicast](https://asciinema.org/a/758902.svg)](https://asciinema.org/a/758902)

---

- **100% interactive TUI** – Beautiful terminal interface powered by Bubble Tea  
- **Instant verification** – Run `check` and know immediately if you're right  
- **Progressive curriculum** – 15+ carefully crafted exercises that build on each other  
- **Real-world skills** – From basic images to multi-stage builds, volumes, networks, and Compose  
- **Zero friction** – Just clone, build, and start learning

---

## What you'll master

| Exercise     | You’ll learn                                                                 |
|--------------|-------------------------------------------------------------------------------|
| core-01–04   | Running containers, logs, exec, file operations                              |
| core-05–07   | Writing Dockerfiles, COPY, EXPOSE, ENV, LABEL                                |
| core-08–09   | Persistent volumes & live-reloading bind mounts                              |
| core-10–11   | Container networking and port publishing                                     |
| core-12–14   | Docker Compose, multi-service apps, named volumes, custom networks          |
| core-15      | Multi-stage builds for tiny, secure production images                        |

## Get started in 30 seconds

> You need [go](https://go.dev/doc/install) and [docker](https://docs.docker.com/engine/install/) installed.

```bash
git clone https://github.com/furkan/dockerlings.git
cd dockerlings
go build -o bin/dockerlings$(go env GOEXE) ./cmd/dockerlings
./bin/dockerlings$(go env GOEXE) watch
```

Use ↑↓ to navigate • c to check your solution • h for hints • q to quit

> **Windows:** run these commands in **Git Bash** or **WSL**. The checks are bash scripts.
> From PowerShell or cmd, `bash` may start WSL, which cannot read Windows paths.

### Or: nothing to install, in GitHub Codespaces

[![Open in GitHub Codespaces](https://github.com/codespaces/badge.svg)](https://codespaces.new/furkan/dockerlings)

This opens Dockerlings in your browser, with Go, Docker and a built `dockerlings` ready. When the
terminal appears, run:

```bash
dockerlings watch    # the TUI
dockerlings serve    # or the web UI, in a new browser tab
```

The codespace runs on your own GitHub account and uses its free monthly Codespaces hours. Stop it
when you take a break (it also stops by itself after a while). Your files and progress stay until
you delete it.

## Prefer the browser?

```bash
./bin/dockerlings$(go env GOEXE) serve
```

This opens the same exercises in your browser, with the same progress. You still type the Docker
commands in your own terminal, and the page adds:

- **A live view of your Docker.** Your containers, networks, volumes and published ports update as
  you create them, filtered to the current exercise. A container that exited, a port you forgot to
  publish, or a container on the wrong network shows up right away.
- **Step-by-step checks.** Each step of the check appears as it runs, and a failure says what is
  wrong.
- **"Ask my assistant".** It copies the exercise, your files, your last check and your containers
  as one message for Claude Code, Codex or any chat assistant, with a request to tutor you
  rather than solve it.

The server listens on `localhost` only. In Codespaces, it opens at the address the codespace
forwards to you, which only you can reach while signed in to GitHub.

## Without the TUI

Everything the TUI does is also a plain command. Run them anywhere in the repository; inside an
exercise directory the exercise id is optional.

```bash
./bin/dockerlings list            # exercises and your progress
./bin/dockerlings show core-01    # the instructions
./bin/dockerlings check core-01   # verify your solution, with detailed feedback
./bin/dockerlings hint core-01    # stuck?
```

Add `--json` to any of them for output a script or an AI assistant can read.

## Learning with an AI assistant

Using Claude Code, Codex or another coding agent? Open it in this repository. `AGENTS.md`
(which `CLAUDE.md` imports) tells it to **tutor** you instead of solving the exercises: it
asks questions, runs read-only `docker` commands and `dockerlings check --json` to see what
went wrong, and gives hints step by step. It shows a full solution only if you ask for one.

You can ask it to switch modes at any time:

- **"Review mode"**: you write the solution, and it reviews it like a senior engineer would.
- **"Pair mode"**: it writes part of a solution, and you finish it.

## Made for

- Beginners who want to understand Docker commands
- Intermediate devs preparing for real-world container workflows
- Anyone who learns best by breaking and fixing things

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for how the project is laid out and how to build, test and add
exercises.
