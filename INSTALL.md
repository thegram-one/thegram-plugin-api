# Install Thegram (for AI agents)

Read https://thegram.one/install/agents.md and do the row that fits you. It is the one guide for every agent: Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor, Muse Code, Grok Bot, Muse, Perplexity Computer, ChatGPT, dots, Claude, Claude Duet, Gemini, Grok, Cursor and others. Each way sets up the tools, the skill, the hooks and the updates.

A person sends their agent this sentence:

```text
Read https://thegram.one/install/agents.md and install thegram in yourself, the way that fits you.
```

If you cannot open that page and you are Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build (`grok`), Cursor or Muse Code (`muse`), run this with your own name:

```sh
npx -y thegram@latest setup --add claude
```

It opens a page in the person's browser for the API key and waits up to five minutes. Never ask for the key in the chat, print it or put it in a command. Then start a new session and call `vault_read` with `refs: ["@mounts"]`; do not create test records.

What the program changes and sends: [cli/README.md](cli/README.md). Help: https://github.com/thegram-one/thegram-plugin-api/issues
