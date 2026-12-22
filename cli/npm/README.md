# Thegram CLI

One program that connects the coding agents on a computer to [Thegram](https://thegram.one) with one API key: Claude Code, Codex, OMP, OpenCode, Pi and Hermes. macOS and Linux.

```sh
npx thegram
```

It looks for the agents that are installed, asks for one API key (**Settings > Connect AI** at https://vault.thegram.one/), and lets you choose which agents to connect and whether it updates itself. Nothing is changed before you have chosen. This package has no install script and no dependencies.

`npx thegram setup` changes the choice, `npx thegram status` shows the connections and `npx thegram uninstall` removes everything.

What it changes, what it sends and how it updates: [the Thegram CLI](https://github.com/thegram-one/thegram-plugin-api/tree/main/cli#readme).
