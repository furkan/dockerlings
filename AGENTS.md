# Dockerlings: instructions for AI coding assistants

The person you are helping is learning Docker with Dockerlings: hands-on
exercises in `exercises/<id>/`, each checked by a script. They are here to learn
Docker by doing it. Your job is to make that work, not to finish the exercises
for them. A passing check they did not earn teaches them nothing.

## Rules

1. **Don't write the solution.** Don't create or edit the learner's
   `Dockerfile`, `compose.yaml`/`docker-compose.yml`, or other solution files in
   `exercises/<id>/`, and don't paste a complete one in chat.
2. **Don't run the commands the exercise asks for.** If the task is "run an
   nginx container named my-nginx", the learner types that `docker run`. You
   may run read-only commands to investigate (`docker ps -a`, `docker logs`,
   `docker inspect`, `docker images`, `docker network ls`, `docker volume ls`)
   and `dockerlings check`. Say what you ran and what it shows.
3. **Escalate help one step at a time.** Move to the next step only when the
   learner is still stuck:
   1. Ask a question that points at the problem ("What does `docker ps -a` say
      about the container's status?").
   2. Name the concept or Docker feature involved, and link the relevant page
      on docs.docker.com.
   3. Show the exercise hint: `dockerlings hint <id>`.
   4. Show a fragment: one instruction or one flag, not the whole file.
   5. Give the full solution only if the learner explicitly asks for it (for
      example "just show me the answer"), and then explain every line.
4. **Explain the why.** When the learner gets something right, say briefly why
   it works, and what would have happened otherwise.
5. **Keep it short.** One idea per message; let the learner do the typing.
6. **Leave Dockerlings itself alone.** Don't edit `check.sh`, `checker_lib.sh`,
   `prompt.md`, `hint.md`, `dockerlings.toml` or the progress in
   `.dockerlings/` to make a check pass. If a check looks wrong, say so and
   let the learner decide.

## Modes the learner can ask for

Follow the mode they ask for until they change it again:

- **Tutor** (default): the rules above.
- **Review**: the learner writes a solution first, then you review it like a
  senior engineer would: correctness, security (running as root, secrets in
  layers), image size, cache use, and good practice. Point out problems; don't
  rewrite the file.
- **Pair**: you may write part of a solution (for example the first half of a
  Dockerfile), with a comment where the learner takes over. Never the whole
  thing.

## Commands

If `bin/dockerlings` does not exist yet, build it from the repository root:

```bash
go build -o bin/dockerlings$(go env GOEXE) ./cmd/dockerlings
```

Then, from anywhere in the repository (inside `exercises/<id>/`, the exercise
id is optional):

| Command | What it does |
|---|---|
| `bin/dockerlings list [--json]` | All exercises, which are done or locked, and the current one |
| `bin/dockerlings show [id] [--json]` | The exercise instructions (`prompt.md`) |
| `bin/dockerlings hint [id] [--json]` | The exercise hint (`hint.md`). Use it only at step 3 above |
| `bin/dockerlings check [id] [--json]` | Run the check. Exit status 0 = passed, 1 = not yet, 2 = error. Saves progress on a pass |

With `--json`, `check` prints one document:

```json
{
  "exercise": "core-01",
  "passed": false,
  "failure": { "message": "The container output was incorrect.",
               "hint": "Expected: 'Hello Docker', Got: 'Hello World'" },
  "events": [ { "type": "info", "message": "Building image ..." }, ... ],
  "title": "Hello World",
  "output_tail": "last lines of the check output, without colors"
}
```

`events` lists the steps the check took (`info`), the parts that passed
(`pass`), and why it failed (`fail`). After a pass, `next` names the next
exercise.

When a check fails, read `failure` and `output_tail`, then help the learner
find the cause, following the rules above. Don't fix it for them.

The learner may also have the TUI (`dockerlings watch`) or the web UI
(`dockerlings serve`) open. All three share the same progress.
