# Crossrig

Set your coding agents up properly, whichever ones you use.

[![platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux-lightgrey)](#install) [![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Why Crossrig](#why-crossrig) • [How it works](#how-it-works) • [Install](#install) • [Connect your agent](#connect-your-agent) • [Test a skill or a rule](#test-a-skill-or-a-rule) • [Commands](#everyday-commands) • [Your data](#your-data)

<p align="center"><a href="https://cdn.jsdelivr.net/gh/aryanVijaywargia/crossrig@main/assets/crossrig-intro.mp4"><img src="./assets/crossrig-intro.webp" width="640" title="Watch with sound" alt="Animation in one continuous shot, with made-up sessions. The Crossrig mark opens into seven lines, one for each coding agent: Claude Code, Codex, OpenCode, Antigravity, Pi, Grok and Cursor. Their past sessions appear as dots, and those where something went wrong turn red. One problem comes closer: a check fails, but your agent sees no error, in 11 of 20 sessions of Claude Code. The agent ran go test with a pipe to tail, it printed FAIL, and the agent got exit code 0. Crossrig shows the line to add to CLAUDE.md, a click adds it, and Undo stands next to it. Then it counts again: 11 of 20 sessions before, 1 of 16 since then. One set of rules reaches Claude Code, Codex, OpenCode and Antigravity, and two skills that nobody uses fade. The lines close into the mark, with the line: Set your coding agents up properly." /></a></p>

Crossrig is a free, open-source tool that reads the past sessions of your coding agents, shows you what keeps going wrong, and helps you fix the setup behind it: your rules, your skills and your MCP servers. It's one program that runs on your own computer, and there's no account to make.

It reads Claude Code, Codex, OpenCode, Antigravity, Pi, Grok and Cursor.

## Why Crossrig

If you work with coding agents every day, some of this will sound familiar:

- **Your agent makes the same mistake every week.** You correct it, and the next session does it again. Crossrig finds what keeps coming back, such as a command that fails every time, or a test that failed while the agent saw no error. It shows you the sessions that prove it, and one change to make.
- **"All tests pass", but they didn't.** Sometimes the last test run failed, or there wasn't one. Crossrig compares what the agent said with what the session shows.
- **You have thirty skills and no idea which ones help.** You see which skills your agents opened, which ones are broken, and which ones nobody used. If you want to know whether a skill is worth it, Crossrig can test it: the same tasks, with the skill and without it.
- **CLAUDE.md says one thing and AGENTS.md says another.** So Claude Code and Codex follow different rules in the same project. Crossrig puts the two side by side, lets you choose where they disagree, and makes one set of rules that both read.
- **You changed your setup and can't tell if it helped.** Crossrig compares the sessions before the change with the ones after it. Often there are too few sessions to know, and then it says so.
- **You want to know what your agents did, and what it cost.** The sessions of all your agents are in one place, by project. You can search them and open each step. Costs are estimates from list prices.

<p align="center"><img src="./docs/home.png" width="800" alt="The Home page of Crossrig with made-up sessions. 10 of 39 sessions had a problem. Below that is one thing to do next, and then the number of sessions, problems, estimated cost and tokens of the last 7 days." /></p>

## How it works

1. **You work as usual.** Your agents already keep a history of their sessions on your computer. You add nothing to your code.
2. **You choose what Crossrig may read.** The first page lists the agents it found. Crossrig opens no session before you say yes.
3. **It shows you what to fix.** The page **Suggestions** has one list of things to do. Each one says what happened, how often, and what to change.
4. **You decide.** Where Crossrig can make the change itself, there's a button for it. Otherwise you copy the change and do it yourself. Crossrig names the file before it writes, and keeps what it needs to undo the change. A file that it repaired or merged can be undone as long as nobody has edited it since.
5. **You see if it helped.** The tab **Done** compares your sessions before and after the change.

Here is an example. An agent ran `go test` in a way that hid the error, so it carried on as if the tests had passed. Crossrig suggests one line for CLAUDE.md:

<p align="center"><img src="./docs/suggestion.png" width="800" alt="A suggestion in Crossrig with made-up sessions: A check fails, but your agent sees no error. go test failed 7 times, and the agent got no error for 5 of them. Below is a line to add to CLAUDE.md, with buttons to copy the change, to say that you did it, or to dismiss it." /></p>

These sessions are made up. In a project of your own, there's also a button that adds the line for you.

Some buttons start your own Claude Code, for example to repair a skill. That uses part of your plan's limit, or costs money if you use an API key, and the page says so before you click.

A few words you'll see: a **skill** is a file of instructions that an agent opens when a task needs it. An **MCP server** gives an agent more tools. **CLAUDE.md** and **AGENTS.md** are the files with your rules for a project.

## Install

There's no ready-made download yet, so you build Crossrig yourself. You need:

- macOS or Linux
- Git and `make`
- Go 1.25 or later
- Node.js 20 or later, and pnpm 9 (`npm install -g pnpm@9`)

```bash
git clone https://github.com/aryanVijaywargia/crossrig.git
cd crossrig
make setup
make build
```

The program is now in `bin/crossrig`. Copy it to a folder on your `PATH`, so that you and your agents can start it from anywhere:

```bash
mkdir -p ~/.local/bin
cp bin/crossrig ~/.local/bin/
```

If your shell doesn't find `crossrig` after that, `~/.local/bin` isn't on your `PATH`. Add this line to your `~/.zshrc` or `~/.bashrc`, and open a new terminal:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

### Look around first

You can try Crossrig with made-up sessions before it reads any of yours. This keeps them in a folder of their own:

```bash
export CROSSRIG_HOME=/tmp/crossrig-demo
crossrig demo
crossrig --open
```

Your browser opens the Home page. Click the entry under **Do next** to see a suggestion and its proof. The sessions are made up, but the **Skills** page also lists the skills that you really have installed.

### Use it with your own sessions

Stop the demo with Ctrl-C, and start Crossrig without that folder:

```bash
unset CROSSRIG_HOME
crossrig --open
```

Choose the agents that Crossrig may read, and press **Read my sessions**. A long history can take a while the first time. After that, Crossrig picks up new sessions by itself while it runs.

> [!TIP]
> Crossrig uses port 8080. If another program has that port, Crossrig takes the next free one and prints its address.

## Connect your agent

You don't have to read the pages yourself. Your agent can ask Crossrig over MCP. Run the line for your agent once:

```bash
claude mcp add --scope user --transport stdio crossrig -- crossrig mcp serve
codex mcp add crossrig -- crossrig mcp serve
```

Then start your agent again in the folder of a project and ask for a check-up. In Claude Code, type `/mcp__crossrig__check_up`. In Codex, write "Do a Crossrig check-up of this project."

If Crossrig may not read this project yet, it asks you first, and only you can answer, not the agent. If your agent can't show the question, it sends you to Crossrig's settings. After the check-up, you can ask things like:

- "What went wrong in this project lately?"
- "How did we solve this error before?"
- "Which skills and servers can I switch off?"

If Crossrig runs on another port than 8080, take the command from the page **Connect an agent**, which has the right address in it.

## Test a skill or a rule

A skill can help, or it can only cost you tokens. To find out, Crossrig gives your own Claude Code the same tasks with the skill and without it. You need Claude Code, signed in or with an API key. On Linux, its sandbox also needs the packages `bubblewrap` and `socat`.

1. Ask your agent to run `crossrig skills guide` and to write a test for your skill.
2. Run `crossrig skills check my-skill`. It proves that the test can tell a right answer from a wrong one, and it uses no model.
3. Run `crossrig skills test my-skill`. At the end it says whether to keep the skill, to try to work without it, or that it's not sure yet.

This small test sees only a large difference. Add `--thorough` to find smaller ones, and harm, with many more runs.

You can also test a line that Crossrig added to a project's CLAUDE.md, or to its AGENTS.md for Codex. A line for Codex is tested with your own Codex. The test does 3 or 4 earlier tasks of that project again, with the line and without it, and says if the problem came up less often and if the tasks still pass their checks. So few runs see only a large difference, and the answer is often "not sure". This test is new: we have done it only once with a real model, and never with a real one of Codex, so read its result as a hint. The tab **Done** in Suggestions has a button for each line that can be tested. In a terminal, it's `crossrig changes test change_12`.

> [!IMPORTANT]
> A test uses part of the limit of your Claude plan, or of your Codex plan for a line in an AGENTS.md, or costs money if you use an API key. The usual test takes about 6 to 24 runs, a thorough one 32 to 128, and Crossrig tells you how many before it asks you to start. The runs work in copies, so they don't change your project. Test only skills that you trust.

## Everyday commands

| Command | What it does |
|---|---|
| `crossrig` | Starts Crossrig. Add `--open` to open it in your browser |
| `crossrig demo` | Loads made-up sessions, to look around |
| `crossrig doctor` | Checks the version, the data file and the port. `--report` prints only counts, for a bug report |
| `crossrig skills test <name>` | Tests whether a skill helps |
| `crossrig changes test <id>` | Tests a line that Crossrig added to a CLAUDE.md or AGENTS.md |
| `crossrig reset` | Deletes the sessions and test results that Crossrig stored. It asks first |

`crossrig <command> --help` explains each one.

## Your data

**Where is it?** In one SQLite file on your computer, `~/.crossrig/coding.db`, with the files of your tests and repairs beside it. Set `CROSSRIG_HOME` to use another folder. Your agent needs to know that folder too: the page **Connect an agent** shows how.

**What leaves my computer?** Crossrig itself sends nothing anywhere. Text reaches a model provider only through your own agent: what Crossrig answers when the agent asks it, and what Claude Code (or Codex, for a line in an AGENTS.md) reads when you start a test, or press a button that lets it repair, compare or write something. That can include files of your project.

**Are secrets hidden?** Crossrig masks the passwords, tokens and keys that it recognises before it stores text from a session. It can't know every form of a secret, so read a session before you share it. If you'd rather keep no text of your sessions, choose **Store no text** on the first page or in Settings. When Crossrig changes one of your files, it keeps the old text of that part or file, so that you can undo it.

**How long does it keep them?** It deletes the text of your sessions after 90 days, and you can change that in Settings. The numbers and the names of your projects stay until you delete them.

**What does it change on my computer?** In your projects and the settings of your agents, only what you agree to, such as a line in CLAUDE.md or a skill that you switch off. Tests and repairs also put copies of what they work on in your cache folder. Crossrig never changes the session histories of your agents, and never reads their sign-ins.

**Who can open the pages?** They open only on your own computer. To open them to your network, set `HOST` to the address of your computer and `CROSSRIG_AUTH_TOKEN` to a long secret. The connection isn't encrypted, so do this only in a network that you trust. Anyone with the token can do everything that you can do on the pages.

**How do I remove Crossrig?** First undo the changes that you don't want to keep, because Crossrig can't undo them after a reset. If you gave Crossrig an API key, delete it in Settings. Then stop Crossrig, run `crossrig reset`, take the MCP server out of your agents with `claude mcp remove --scope user crossrig` or `codex mcp remove crossrig`, and delete the program and the folder `~/.crossrig`.

<details>
<summary>All settings</summary>

| Variable | What it does |
|---|---|
| `CROSSRIG_HOME` | The data folder. The default is `~/.crossrig` |
| `PORT` | The port. Without it, Crossrig takes 8080 or the next free one |
| `HOST` | The address to listen on. The default is `127.0.0.1` |
| `CROSSRIG_AUTH_TOKEN` | The token that every request then needs. Required when `HOST` is not this computer |
| `CROSSRIG_ALLOWED_HOSTS` | More names or addresses under which Crossrig answers, with commas between them. You need it with `HOST=0.0.0.0` |
| `CROSSRIG_AI_DISABLED=1` | Turns off the buttons that start Claude Code or Codex, and the MCP server. The test commands still work |

</details>

## Project status

Crossrig is young. The pages, the suggestions, the MCP server and the tests of skills work today. The test of a line in CLAUDE.md is an early version. This is what it can't do yet, or what we haven't tried:

- **Agents.** Claude Code and Codex are the best supported. Cursor's histories have no results and no token counts, so Crossrig can say less there. The readers for Cursor, Grok and Pi were only tested with made-up sessions.
- **Repairs and skill tests** run with Claude Code only. A line that Crossrig added is tested with Claude Code or Codex. Tests with a real model were only tried on macOS, and none with Codex yet.
- **Windows** isn't tested, and repairs and tests are switched off there.
- **Other computers.** Crossrig sees only the sessions on the computer it runs on.

## Learn more

- [`docs/code.md`](docs/code.md) explains how each part works, and why.
- [`AGENTS.md`](AGENTS.md) has the rules for changing the code, for people and for agents. `make help` lists the build commands.
- [`contracts/openapi/openapi.yaml`](contracts/openapi/openapi.yaml) describes the API.

Crossrig started as a part of [Continua](https://github.com/aryanVijaywargia/Continua), which records the agents that you build yourself and shows each run step by step.

Found a bug or missing something? [Open an issue](https://github.com/aryanVijaywargia/crossrig/issues).

## License

Crossrig is free and open source under the [MIT license](LICENSE).
