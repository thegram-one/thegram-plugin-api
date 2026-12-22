# Thegram CLI

One program that connects the coding agents on a computer to [Thegram](https://thegram.one) with one API key: Claude Code, Codex, OMP, OpenCode, Pi and Hermes. macOS and Linux.

```sh
curl -fsSL https://ota.thegram.one/cli/install.sh | sh
```

It looks for the agents that are installed, asks for one API key (**Settings > Connect AI** at https://vault.thegram.one/), and lets you choose which agents to connect and whether it updates itself. Nothing is changed before you have chosen.

| Command | |
| --- | --- |
| `thegram setup` | connect, or change what you chose; an agent you leave out is disconnected |
| `thegram status` | the connections, the key and the version |
| `thegram key` | replace the API key, for every agent and the sessions already running |
| `thegram update` | update now |
| `thegram uninstall` | remove every connection and the program |

Without questions, for a server or an agent that installs it:

```sh
curl -fsSL https://ota.thegram.one/cli/install.sh | THEGRAM_API_KEY=... sh -s -- --agents claude,codex --auto-update on
```

`--agents` takes `claude`, `codex`, `omp`, `opencode`, `pi`, `hermes`, `all` or `none`.

## What it does to an agent

Each chosen agent gets one MCP server named `thegram` that runs `~/.thegram/bin/thegram mcp <agent>`. That program passes the agent's MCP messages to `https://vault.thegram.one/mcp` with the key, names the agent and its session, and tells Thegram when the session ends. It sends nothing else.

- An earlier connection with an API key is replaced. In Claude Code the `thegram-api` plugin is uninstalled, because two connections give the agent two sets of the same tools.
- A connection by sign-in (OAuth) is shown and left as it is.
- Only the `thegram` entry of an agent's settings changes.

The key is kept once, in `~/.thegram/credentials`, readable by you alone. It is not written into any agent's settings.

## Updates

With automatic updates on, the program asks `https://ota.thegram.one` for a newer release when an agent starts it, at most once an hour and without holding the agent up. A release is installed only when it is signed with Thegram's release key, is newer than the one installed, and starts and reaches Thegram on this computer. Otherwise the installed program stays, and `thegram status` says why. Running sessions keep the program they started with.

## Develop

```sh
go test -race ./...
./build.sh
```

`./licenses.sh` renews `licenses.txt` after a dependency changes.

To release, raise `VERSION`, merge, and run `./release.sh` with `thegram-ota` on the `PATH`. The signing key stays on the publisher's machine (`~/.config/thegram-ota/cli-signing.ed25519`); its public half is `releaseKey` in `update.go`. Installed programs trust no other key, so losing it means every person has to install again.
