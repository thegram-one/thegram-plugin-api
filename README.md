# Thegram for API-key agents

Thegram is the AI knowledge base for enterprise AX: it turns scattered documents and decisions into linked goals, decisions, requirements, evidence and sources that people and coding agents read as one record, with every change kept as history. This plugin connects coding agents and backend services to Thegram with a scoped API key instead of OAuth, and gives them the same memory skill: find an earlier decision, list a project's open risks, count records exactly, or remember what you tell it to keep.

Send your agent this sentence, whichever agent it is:

```text
Read https://thegram.one/install/agents.md and install thegram in yourself, the way that fits you.
```

It finds its own way in the guide and sets up the tools, the skill, the hooks and the updates. The rest of this page is for doing it by hand.

Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor and Muse Code connect one way: with the Thegram program in [cli](cli/README.md). One command installs it, and the same command updates it.

| AI | How it connects | To update |
| --- | --- | --- |
| Claude Code, Codex, OMP, OpenCode, Pi, Hermes, Grok Build, Cursor, Muse Code, including the Code tab of the Claude app and Codex in the ChatGPT app | The command below, with one API key (recommended) | The same command |
| Claude and ChatGPT chats on the web, mobile and in the app | Sign in: https://thegram.one/install/ | Nothing to do |
| Gemini app | Custom app, sign in: https://github.com/thegram-one/thegram-plugin-gemini | Nothing to do |
| Grok Bot | The program as its own MCP server: the sentence above | By itself |
| Muse, Perplexity Computer | Their own connector with an API key: the sentence above | Nothing to do |
| Cursor, Grok, backend services | The [address and an API key](#2-other-mcp-clients-and-backend-services), entered in the app | Nothing to do |

Do not add a Thegram plugin beside the program. Two registrations of the `thegram` server give the agent two sets of the same tools; the program replaces an earlier one.

## Install and update by hand

Run one of these in the terminal. On macOS and Linux Homebrew comes first; without Homebrew use npx, without either use sh. On Windows use PowerShell, or npx.

Homebrew:

```sh
brew update && brew install thegram-one/tap/thegram && thegram setup
```

npx:

```sh
npx -y thegram@latest
```

sh:

```sh
curl -fsSL https://ota.thegram.one/cli/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://ota.thegram.one/cli/install.ps1 | iex
```

The first time, it asks for an API key, which you create at https://vault.thegram.one/settings/ai-connect. It finds the agents on the computer, lets you check which ones to connect, and asks whether to show them at work in Thegram and whether to update itself. Then start a new session of your agent; in Codex, approve the hooks once in `/hooks`. An agent you connected by sign-in is not marked in the list: mark it, and the program moves it to this way. The key is kept in one file that only you can read. [cli/README.md](cli/README.md) says what the program changes, what it sends and how to remove it.

## 1. Issue a scoped key

Sign in at https://vault.thegram.one/, open **Settings > Connect AI**, and name the key for the agent or service. A new key follows your shared permissions, which allow every vault until you narrow them; to give one key less, turn on **Set this key separately** while making it, or change it there later. Writing needs edit access. A key expires after 90 days unless you choose another period, and its secret is shown once. It cannot exceed your vault membership or your organization's policy, and a vault grant is not a sandbox for single documents.

The Thegram program connects every agent on a computer with one key. For an app you connect by hand, use a separate key for each. Never paste the key into a command argument, a repository, shell history or a URL.

## 2. Other MCP clients and backend services

For Cursor, Grok and your own services. Every host uses one endpoint and sends the key as `Authorization: Bearer <key>`.

| Setting | Value |
| --- | --- |
| MCP server URL | `https://vault.thegram.one/mcp` |
| Transport | Streamable HTTP |
| Authentication | API key / Bearer token |
| Header name | `Authorization` |
| Header value | `Bearer <key>` |

If the client has a Bearer-token field, enter just the key without a second `Bearer ` prefix. This is MCP over HTTP (JSON-RPC 2.0), not a REST API: use the client's MCP SDK, let it send `initialize`, negotiate the protocol version and carry the returned session headers, and include the Bearer header on every request. Do not guess routes from tool names. Keep the key in an encrypted credential store or a server-side secret manager, send it only to `vault.thegram.one`, and never follow a redirect with it. Only connect services you trust: they receive the key and can reach the authorized data. A client that cannot send a custom `Authorization` header cannot be used; do not expose the key in a frontend.

## 3. Verify without writing

Start a new agent session; installation does not change a running one. Ask:

```text
Which Thegram vaults can you read? Read only: do not create or change any records.
```

The agent should call `vault_read` with `refs` `["@mounts"]` and list the vaults the key reaches (its own vaults and any read-only shared vaults). If it fails, stop: do not fall back to a local app or to a different vault. HTTP 401 means the key is missing, malformed, expired or revoked; `AGENT_SCOPE_DENIED` means the key was not granted that vault. Do not create test records in real memory to prove the connection.

## 4. Revoke and rotate

Revoking the key in **Settings > Connect AI** stops server access; removing only the host's connection does not revoke it. To rotate, issue a new scoped key, run `thegram key` (or update the app you connected by hand), verify read-only access, then revoke the old key. Never share a key to resolve another person's error.

## Data and permissions

Memory requests go to `https://vault.thegram.one/mcp`. Requests can contain search words and query conditions, selected document and record identifiers, and content and source references the user authorizes the agent to save. The server returns the authorized vault data, as requested through that key. Each agent has its own access scope; manage grants and disconnect agents in **Settings > Connected agents** at https://vault.thegram.one/settings/agents.

Retrieval and drafts stay read-only. Writes stay within the approved purpose and destination, and require the user's authorization. The plugin itself fetches nothing. This plugin declares no local MCP command, lifecycle hook or script, and bundles no credential: the only secret is the key you enter, and Claude Code keeps it in the system credential store.

- Privacy: https://vault.thegram.one/legal/privacy
- Terms: https://vault.thegram.one/legal/terms
- Docs: https://docs.thegram.one
- Support: https://github.com/thegram-one/thegram-plugin-api/issues

License: [Apache-2.0](LICENSE). [NOTICE](NOTICE) reserves the Thegram name and logo; the Thegram service and apps are provided under their own [terms](https://vault.thegram.one/legal/terms).

## Knowledge and managed work

Version 5.20.2 lists a key six tools: the four knowledge tools (`vault_query`, `vault_read`, `vault_add`, `vault_change`), `vault_curate` and `vault_skill`; `vault_curate` only puts back a change set of the server's own link repairs, and a record that rests on one that changed says so where it is read; the existing connection settings are unchanged. The optional skill routes requests to the connected server and points to `WORK.md`, the loop an agent follows for tasks and project documents: pull an open task (or turn what a person asks, in conversation or in a comment written to it, into one), take it by setting `status` `active`, which holds it for two hours and longer while the agent works, do it, close it by setting `status` `completed` in one edit (evidence, a handoff and a comment are optional), and write work that repeats as a skill; `## Architecture` and `## Handoff` are edited in place, never appended to. Only a task has a status. Before the first document or records write it reads one short guide, `@guide/write`, so a new document goes where it fits and each fact gets the record type its meaning needs; a write's receipt is what was stored, so it reads back only what a warning names; `@guide/types`, `@guide/body` and `@guide/edit` hold the detail. Earlier four-tool servers work without these references. No additional access or sign-in is required for an existing connection.

The skill is written once, in the Thegram MCP server (`thegram-vault`, `rust/vaultd/crates/mcp/src/skills/thegram-cloud/SKILL.md`), which sends it to Claude. `scripts/skill-copies.sh sync` there copies it into this repository and into `thegram-plugin-codex` byte for byte, and its `check` (on every skill change and nightly) names a copy that drifted. Do not edit `skills/thegram-cloud/` here; change the server's skill and sync it.

An uploaded file (hwp, docx, xlsx, pptx, pdf …) needs no tool of its own: ask about it by its name and the agent reads its content with `vault_query` and `vault_read` and answers from it. Since 5.15.0 the server no longer lists the fourteen `vault_file_*` tools or `vault_skill_write` to a key; a client that still calls one is answered `Unknown tool` until it reconnects and reads the tool list again. A file itself is edited in the Thegram app.

Asked to register the person's own to-do or appointment, the agent files it with `vault_add {op:"note", type:"task"|"event"}`: a task the person owns (nobody is told, it waits for no approval and needs no criterion) or an event at its time, which their Thegram home and schedule show. A task written with a person's name as its owner asks that person, who is told in its thread; the answer's `told` names who was. The cloud tools expose no Inbox proposal operation, and none of this changes API-key permissions.
