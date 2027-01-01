# Thegram CLI

One program that connects the coding agents on a computer to [Thegram](https://thegram.one) with one API key. Thegram is a shared drive of knowledge for you and your teams: documents and the decisions, requirements, failures and events recorded in them, skills, and files of any kind but video. When new work begins, an agent looks up what was decided, what must be kept and what already failed; as it works, it writes down a correction, a failure or a decision. It connects Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor and Muse Code. macOS, Linux and Windows.

Install it and update it with the same command:

```sh
brew update && brew install thegram-one/tap/thegram && thegram setup
```

Without Homebrew: `npx -y thegram@latest`. Without either: `curl -fsSL https://ota.thegram.one/cli/install.sh | sh`, or take the program from the [releases](https://github.com/thegram-one/thegram-plugin-api/releases) and run `./thegram setup`. On Windows, in PowerShell: `irm https://ota.thegram.one/cli/install.ps1 | iex`, or npx.

It looks for the agents that are installed, the Claude Code inside the Claude desktop app and the Codex inside the ChatGPT desktop app included (macOS), asks for one API key (**Settings > AI connections** at https://vault.thegram.one/), and lets you choose which agents to connect and whether it updates itself. Nothing is changed before you have chosen.

| Command | |
| --- | --- |
| `thegram setup` | connect, or change what you chose; an agent you leave out is disconnected |
| `thegram status` | the connections, the key and the version |
| `thegram key` | replace the API key, for every agent and the sessions already running |
| `thegram update` | update now |
| `thegram uninstall` | remove every connection and the program; run it before you remove the package |

## Without a terminal

An agent can run it, and so can a server. It then asks nothing: the first time it connects every agent it finds, with hooks and automatic updates on; later it keeps what was chosen.

```sh
npx -y thegram@latest setup --add claude
```

| Option | |
| --- | --- |
| `--add claude,codex` | connects these as well and leaves the others as they are; `none` only installs the program |
| `--agents claude,codex` | connects exactly these: one that is connected and left out is disconnected; also `all` or `none` |
| `--auto-update on`, `--hooks on` | or `off` |

The names are `claude`, `codex`, `omp`, `opencode`, `pi`, `hermes`, `grok`, `cursor` and `muse`.

The API key is not given to the agent. With a browser on the computer, the program opens a page on `127.0.0.1` where the person enters it, and waits up to five minutes. The page has an address nobody can guess, takes the key only from itself and closes when it has one. On a server, in a container or over SSH, store the key as the secret `THEGRAM_API_KEY` of that environment first.

## An agent that is not on the list

An agent that can start an MCP server on its own computer, such as Grok Bot, adds this one to its settings:

```text
command    ~/.thegram/bin/thegram   (the full path)
arguments  mcp "Grok Bot"
```

The name is how it appears in Thegram. The guide for agents has the whole way: https://thegram.one/install/agents.md.

## What it does to an agent

Each chosen agent gets one MCP server named `thegram` that runs `~/.thegram/bin/thegram mcp <agent>`. That program passes the agent's MCP messages to `https://vault.thegram.one/mcp` with the key, names the agent and its session, and tells Thegram when the session ends. With hooks on, it also reports what the agent is doing (below). It sends nothing else.

- An earlier Thegram connection is replaced: the entry with an API key, and in Claude Code, Codex, OMP and OpenCode the earlier Thegram plugin and its marketplace, because two connections give the agent two sets of the same tools.
- A connection by sign-in (OAuth) is shown and left as it is, unless you choose that agent yourself; `all` does not include it.
- Nothing else in an agent's settings changes. No instruction file of yours (`AGENTS.md`, `CLAUDE.md`) is written, and none is needed. Grok Build takes the lines of the start from no hook, so they are a file of their own there, `~/.grok/rules/thegram.md`.

The key is kept once, in `~/.thegram/credentials` (`%USERPROFILE%\.thegram` on Windows), readable by you alone. It is not written into any agent's settings.

## Hooks

`thegram setup` asks whether you want to see your agents at work in Thegram (`--hooks on|off`, on unless you say off). It then adds hooks to each chosen agent, beside the ones already there:

| | Told at the start how to use Thegram | Working, waiting or idle | Subagents | Comments while it works | Comments wake it at rest | Where |
| --- | --- | --- | --- | --- | --- | --- |
| Claude Code | yes | yes | yes | yes | in the terminal, from 2.1.335; not `claude -p` or an app that runs it | `~/.claude/settings.json` |
| Codex | yes | yes | yes | yes | no; they come with the next prompt | `~/.codex/hooks.json`; Codex runs them after you approve them once in `/hooks` |
| OMP | yes | yes | yes | yes | yes | `~/.omp/agent/extensions/thegram-cli.ts` |
| OpenCode | yes | yes | no | no | no | `~/.config/opencode/plugins/thegram-cli.js` |
| Pi | yes | working or idle | no | yes | yes | `~/.pi/agent/extensions/thegram-cli.ts` |
| Grok Build | yes | yes | yes | yes | no; they come with its next step | `~/.grok/hooks/thegram-cli.json`, `~/.grok/rules/thegram.md` |
| Cursor | yes | yes | no | yes | no; they come with its next step | `~/.cursor/hooks.json` |
| Muse Code | yes | yes | no | yes | no; they come with the next prompt | `~/.config/muse/settings.json` |
| Hermes | yes | while it uses Thegram | no | with the answer to its next call to Thegram | no | `~/.hermes/plugins/thegram` |
| An agent that is not on the list | by the skill it saves | while it uses Thegram | no | with the answer to its next call to Thegram | no | no hooks: the program follows its calls |

Each open window is one session in Thegram, also when one app holds several Codex conversations. OpenCode is one session for each project folder.

A report says `working`, `waiting` or `idle`; one word for the kind of work (`command`, `edit`, `read`, `approval` …); the name of the folder, not its path; the names of the subagents; and whether a comment would reach the agent now or only when it is spoken to again. Commands, file names and contents, prompts and answers never leave the computer. A report goes out when this changes and once a minute while the agent is open, every five seconds while it uses Thegram, over the connection the agent already has. Its answer brings the comments.

A session hears the comments on work a person gave it, the answers in a thread it wrote in, and a comment that calls it with `@`; never its own, and not those of another session with the same key. They come between two steps of its work, at the end of a turn, or, at rest, within a few seconds. Each says who wrote it, whether it is a person's request or an opinion, and how to answer. Agents that only answer each other get no more after twelve comments in a row, until a person writes.

At the start of a conversation each agent is told in a few lines how to use Thegram. When new work begins, it looks once for what was decided, what must be kept and what already failed. As it works, it writes a requirement when the person corrects it or says how it is to be from now on, a failure when it was wrong or a try did not work, and a decision when something was chosen. It writes only what later work would need, and never a secret. A plan, a spec or a result goes in the project's document, unless the person asks for a file. When it is to make something, it looks once for a skill among the ones the person chose to have, and follows it when it fits. What it tells the person and writes in documents is in full sentences, in the person's language. Claude Code, Codex, OMP and Pi are told again after the conversation was compacted; OpenCode and Grok Build have the lines in every request; Hermes, Cursor and Muse Code are told once. Subagents are not told, and in Grok Build the lines tell them to leave Thegram to the agent that called them. With `--hooks off` no agent is told.

## Updates

With automatic updates on, the program asks `https://ota.thegram.one` for a newer release when an agent starts it, at most once an hour and without holding the agent up. A release is installed only when it is signed with Thegram's release key, is newer than the one installed, and starts and reaches Thegram on this computer. Otherwise the installed program stays, and `thegram status` says why. Running sessions keep the program they started with. An update also renews the hooks of the connected agents; sessions started after that use them.

On Windows a program that is running cannot be overwritten: the new one takes its name, the old one is set aside and removed when nothing runs it.

Agents run the program in `~/.thegram`, which is what updates itself. A package brings the first one: when the package and that program differ, the newer of the two is used, so nothing needs doing with automatic updates on. With them off, run `thegram update` or the install command again. `brew install` alone can stay at the version of the last `brew update`, and `npx thegram` without `@latest` runs a `thegram` that is already installed, which is why the commands above have both.

## Develop

```sh
go test -race ./...
./build.sh
```

`./licenses.sh` renews `licenses.txt` after a dependency changes.

The CLI and the plugins for Claude, ChatGPT and Gemini have one version. To release, set `VERSION` to it, the same as `.claude-plugin/plugin.json` and `marketplace.json` here and the manifests of the other three repositories, merge, and push the tag `cli-v<version>` on that commit: `cli-release.yml` builds the programs and packages and puts them in a GitHub release. It also publishes to npm when the repository variable `NPM_TRUSTED_PUBLISHING` is `on`; until then run `npm publish --access public` with the address of the release's `.tgz`. npm scans a new version for 5 to 15 minutes before it can be installed. Then run `./release.sh` with `thegram-ota` on the `PATH`. It checks that this computer builds the same programs byte for byte, publishes them to ota.thegram.one and renews the Homebrew formula in `thegram-one/homebrew-tap`. The signing key stays on the publisher's machine (`~/.config/thegram-ota/cli-signing.ed25519`); its public half is `releaseKey` in `update.go`. Installed programs trust no other key, so losing it means every person has to install again.
