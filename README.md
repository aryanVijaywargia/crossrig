# Crossrig

Set your coding agents up properly, whichever ones you use.

[Why](#why) • [Install](#install) • [Connect an agent](#connect-an-agent) • [Test a skill or a rule](#test-a-skill-or-a-rule) • [Your data](#your-data) • [Commands](#commands)

<p align="center"><img src="./docs/home.png" width="800" alt="The start page with made-up sessions: 10 of 39 sessions had a problem, one thing to do next, and numbers for sessions, problems, cost and tokens." /></p>

You use Claude Code for one thing, Codex for another, and maybe Cursor or OpenCode on the side. Each has its own
rules, skills and MCP servers. Crossrig reads the past sessions that these agents already keep on your computer, shows
what goes wrong again and again, and helps you to repair the setup behind it.

## Why

- **Your agent makes the same mistake every week.** Crossrig finds what came back: checks that hide their error,
  commands that keep failing, tests that were "all green" and never ran. Each suggestion shows the sessions that
  prove it.
- **You have thirty skills and don't know which ones help.** You see who opened each one, what fails in it, and what
  nobody has used. Crossrig can also test a skill: the same tasks with it and without it.
- **CLAUDE.md and AGENTS.md say different things.** Crossrig compares the two, lets you choose where they disagree,
  and writes one set of rules for all agents of the project.
- **You changed something and can't tell if it helped.** Crossrig compares the sessions before and after, and says so
  when nobody can know.
- **You want to see what an agent did yesterday.** All sessions of all agents are in one place, by project, with
  what they cost.

Crossrig changes nothing before you say yes. Every change can be undone, and it names the file before it writes.

It reads Claude Code, Codex, OpenCode, Antigravity, Pi, Grok and Cursor. Cursor's files have no results and no tokens,
so there it can say less.

## Install

There is no release yet, so you build it. You need Go 1.25, Node 20 and pnpm 9.

```bash
git clone https://github.com/aryanVijaywargia/crossrig.git
cd crossrig
make setup
make build
./bin/crossrig --open
```

The page asks what Crossrig may read, before it reads anything. To look around with made-up sessions first, use a
data folder of its own:

```bash
CROSSRIG_HOME=/tmp/crossrig-demo ./bin/crossrig demo
CROSSRIG_HOME=/tmp/crossrig-demo ./bin/crossrig --open
```

## Connect an agent

Your agent can ask Crossrig itself: how a command went before, what usually goes wrong here, where something was solved.

```bash
claude mcp add --scope user --transport stdio crossrig -- crossrig mcp serve
codex mcp add crossrig -- crossrig mcp serve
```

Then type `/mcp__crossrig__check_up` in Claude Code, or ask Codex for a Crossrig check-up of this project. The agent
shows you a question, and only your own answer lets Crossrig read the sessions of that project. The page **Connect an
agent** has these commands ready to copy.

## Test a skill or a rule

Does a skill help, or does it only cost tokens? Ask your agent to run `crossrig skills guide` and to write a test.
Then start the runs yourself:

```bash
crossrig skills test my-skill
```

A line that Crossrig added to your CLAUDE.md, or to your AGENTS.md for Codex, can be tested on earlier work of the same
project. The page shows the command after you added the line:

```bash
crossrig changes test change_12
```

Both say how many runs they need and ask before they start. The runs use your own Claude Code, or your own Codex
for a line in an AGENTS.md, so they use a part of your plan's limit, or cost money with a paid API key. They work in closed copies of the project, never in the project.

## Your data

Everything stays on your computer. Crossrig keeps what it read in one file, `~/.crossrig/coding.db`, with secrets
masked, and deletes the text after 90 days. In **Settings** you can change that, store no text at all, or delete
everything. It never writes into the session files of your agents, and never opens their sign-in files.

The server listens only on this computer. For another address set `HOST` and `CROSSRIG_AUTH_TOKEN`. Who has that token
can do all that you can do on the pages, also start an agent.

| Variable | What it does |
| --- | --- |
| `CROSSRIG_HOME` | The data folder. The default is `~/.crossrig` |
| `PORT` | The port. Without it, Crossrig takes 8080 or the next free one |
| `HOST` | The address to listen on. The default is `127.0.0.1` |
| `CROSSRIG_AUTH_TOKEN` | The token that every request then needs. Required when `HOST` is not this computer |
| `CROSSRIG_ALLOWED_HOSTS` | More host names under which the server answers |
| `CROSSRIG_AI_DISABLED=1` | Crossrig starts no agent, and answers none |

## Commands

| Command | What it does |
| --- | --- |
| `crossrig` or `crossrig serve` | Starts the server. `--open` opens the page |
| `crossrig demo` | Loads made-up sessions |
| `crossrig mcp serve` | Answers a coding agent over MCP |
| `crossrig skills guide`, `check`, `test` | Writes, checks and runs the test of a skill |
| `crossrig changes test` | Tests a line that Crossrig added to a CLAUDE.md |
| `crossrig doctor` | Shows the version, the data and the port. `--report` has only counts, so you can share it |
| `crossrig reset` | Deletes the data file and the results of tests |

## Work on Crossrig

`make help` lists what there is. `make lint test build` is what the checks on GitHub do. [AGENTS.md](AGENTS.md) has the
rules, and [docs/code.md](docs/code.md) how each part works.

Crossrig was a part of [Continua](https://github.com/aryanVijaywargia/Continua) until December 2026.
