# Notes for agents

Crossrig reads the past sessions of a person's coding agents (Claude Code, Codex, OpenCode, Antigravity, Pi, Grok,
Cursor), shows what goes wrong and what it costs, and helps to repair their setup. One Go program, `crossrig`, has the
server, its API, the pages (React) and an MCP server. All data stays on the person's computer.

Read [docs/code.md](docs/code.md) for the part that you change, before you change it. It says why things are as they
are. When code and notes differ, trust the code, and correct the note.

## Where things are

| Folder | What it has |
| --- | --- |
| `cmd/crossrig` | The commands |
| `internal/agentlog` | The readers of the session histories, one folder for each agent. `samplekit` writes made-up ones |
| `internal/coding` | `coding.db`: the import, the findings, the comparison of changes. `answers` has the only sentences about them |
| `internal/coding/helper`, `repair` | Runs of the person's own Claude Code that repair something |
| `internal/coding/skillsuite`, `skilltest`, `changetest`, `verdict` | Tests of skills and of added lines |
| `internal/agentsetup` | The only code that writes into the files of an agent |
| `internal/mcpserver` | The tools for coding agents |
| `internal/api` | The handlers of the API, `/api/coding/*` |
| `internal/redact`, `keys`, `sqlite`, `config` | Masking of secrets, the stored API key, SQLite files, settings from the environment |
| `contracts/openapi/openapi.yaml` | The API. The Go and TypeScript types come from it |
| `db/schema/coding`, `db/queries` | The schema and the queries of `coding.db` |
| `web/src/pages/coding` | The pages. `fixture` has the same API on made-up data |
| `scripts/codingeval`, `scripts/plantedskills` | Checks with real models: do the MCP tools help, does a skill test find a known effect |

## Rules that must not break

**Privacy**

- Nothing leaves the computer, except what the person's own agent sends when they start a run.
- Read nothing before the consent, and only what it covers. Each write asks again if the permission is still there.
- Mask secrets before anything is stored. Text of a person is only in the tables that `docs/code.md` names.
- Never open a sign-in file of an agent. Ask its program who is signed in.
- Nothing of one project reaches an agent that works in another one, except numbers and what both have.
- Real sessions, paths, names or counts never go into the repository. Use `samplekit`.

**Safety**

- Only the person agrees to a change. An argument of a tool never does.
- Before a click, say which file changes and if a run uses the plan or costs money.
- Every change can be undone. Store the way back before the file changes, and change nothing in a file that has another
  text than the person saw.
- Never write into a file of an agent outside of `internal/agentsetup`, never delete a skill or a server, and never
  touch a hook, a permission rule or a script.
- Only this computer, or a client with the access token, may start a run, take a key or save a file (`mayUseHelpers` in
  `internal/api`).
- Never suggest a way around something that a person, a rule or a hook refused.
- An agent that Crossrig starts has no shell and no network, and works on a copy. Runs of tests are locked into theirs.

**Honest answers**

- "Not known" is an answer. Never turn missing data into "fine", 0 or "never used".
- A cost is an estimate, and a run is never free: it uses a part of the plan's limit.
- A limit in `verdict`, `compare.go` or `together.go` changes only with a new simulation of its error rate.

**Speed**

- A page never waits for the search for findings (`DB.Quick`), and never for a look at a folder.
- Charts read the tables `activity`, `tool_uses` and `command_uses`, and Home `spending` and `work` too, never all steps.

**The pages**

- Each problem is there once, with one main button, and its proof a click deeper. The simple view is the default.
- What a person can do is one list, `useToDo` in `suggestions/toDo.ts`.
- Name files with their full path. Name the agent, never a bare "never used".
- Plain English, short sentences. It is for people who don't know the code.

## Change something

- **The API**: edit `openapi.yaml`, run `make generate`, then write the handler. Never edit generated files
  (`contracts/generated`, `openapi.bundle.yaml`, `internal/api/server_gen.go`, `db/gen`).
- **A query**: edit `db/queries`, run `make generate`.
- **The schema**: add the next `NNNN_name.sql` in `db/schema/coding`. The files that are there are fixed, comments too:
  a person has data made with them. `cmd/crossrig/reset_test.go` has the number of the last one.
- **A reader**: raise its `readerVersion` when it finds something else in the same file, and `totalsVersion` in
  `cost.go` when only the sums change.
- **A finding**: it needs a planted fact and a trap in `samplekit.WriteFacts`, and a `measured`.
- **A page**: try it with 0, 1 and many items, with a load that fails, at 1280 px and on a phone.

## Check it

```bash
make lint
make test        # all, or: go test ./internal/coding/answers
make build && CROSSRIG_HOME=$(mktemp -d) ./bin/crossrig demo
```

- The Go tests need no network and no account. Those of `changetest`, `skillsuite` and `skilltest` take minutes: run
  the packages at the same time, and only the tests that failed while you repair.
- After a change of the lock or with a new Claude Code: `CROSSRIG_TEST_CLAUDE=$(which claude) go test -run TestRealClaude
  ./internal/coding/...`. It is the real program with a scripted model. For Codex: `CROSSRIG_TEST_CODEX=$(which codex)` and
  `TestRealCodex`, in `skilltest` and `changetest`.
- Never run `git add -A` while a test runs: some make a home folder inside the repository.
- Never skip or delete a test to get green.

## Left from Continua

Crossrig was a part of Continua until December 2026. `Continua-955` in an old commit message is pull request or issue
955 of `aryanVijaywargia/Continua`; the last commit from there is 779e2d23. These stay, so that data copied from there
works: the mark `made-by-continua` in test results, folders set aside as `.continua-*`, and `~/.continua` is closed for
test runs. The schema files still say Continua, because they are fixed. An API key has to be entered again, because the
keychain has it under the old name.
