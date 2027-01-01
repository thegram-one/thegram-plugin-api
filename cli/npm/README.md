# Thegram CLI

One program that connects the coding agents on a computer to [Thegram](https://thegram.one) with one API key. Thegram is a shared drive of knowledge for you and your teams: documents and the decisions, requirements, failures and events recorded in them, skills, and files of any kind but video. When new work begins, an agent looks up what was decided, what must be kept and what already failed; as it works, it writes down a correction, a failure or a decision. It connects Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor and Muse Code. macOS, Linux and Windows.

```sh
npx -y thegram@latest
```

Run the same command to update.

An agent installs it for itself with `npx -y thegram@latest setup --add claude` (its own name). The person enters the key on a page that opens in the browser, not in the chat. The guide for every agent: https://thegram.one/install/agents.md.

It looks for the agents that are installed, asks for one API key (**Settings > AI connections** at https://vault.thegram.one/), and lets you choose which agents to connect and whether it updates itself. Nothing is changed before you have chosen. This package has no install script and no dependencies.

`npx -y thegram@latest status` shows the connections and `npx -y thegram@latest uninstall` removes everything.

What it changes, what it sends and how it updates: [the Thegram CLI](https://github.com/thegram-one/thegram-plugin-api/tree/main/cli#readme).
