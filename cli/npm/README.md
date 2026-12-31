# Thegram CLI

One program that gives the coding agents on a computer one shared memory, [Thegram](https://thegram.one), with one API key. An agent looks up what was decided, what must be kept and what already failed before it starts, and writes down a correction, a mistake or a decision as it happens. It connects Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor and Muse Code. macOS, Linux and Windows.

```sh
npx -y thegram@latest
```

Run the same command to update.

An agent installs it for itself with `npx -y thegram@latest setup --add claude` (its own name). The person enters the key on a page that opens in the browser, not in the chat. The guide for every agent: https://thegram.one/install/agents.md.

It looks for the agents that are installed, asks for one API key (**Settings > Connect AI** at https://vault.thegram.one/), and lets you choose which agents to connect and whether it updates itself. Nothing is changed before you have chosen. This package has no install script and no dependencies.

`npx -y thegram@latest status` shows the connections and `npx -y thegram@latest uninstall` removes everything.

What it changes, what it sends and how it updates: [the Thegram CLI](https://github.com/thegram-one/thegram-plugin-api/tree/main/cli#readme).
