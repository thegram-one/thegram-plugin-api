# Thegram for API-key agents

Thegram is the AI knowledge base for enterprise AX: it turns scattered documents and decisions into linked goals, decisions, requirements, evidence and sources that people and coding agents read as one record, with every change kept as history. This plugin connects coding agents and backend services to Thegram with a scoped API key instead of OAuth, and gives them the same memory skill: find an earlier decision, list a project's open risks, count records exactly, or remember what you tell it to keep.

Use it when the host cannot complete a browser sign-in: Claude Code on a server, Codex, OpenCode, OMP, or a service that speaks MCP over HTTP. If you can sign in with your Thegram account, use the OAuth plugin for your host instead.

| Host | Plugin | Sign-in |
| --- | --- | --- |
| Claude: claude.ai, Claude desktop, Claude Code, the Claude directory | https://github.com/thegram-one/thegram-plugin | OAuth |
| Codex and ChatGPT | https://github.com/thegram-one/thegram-plugin-codex | OAuth |
| Gemini (custom app) | https://github.com/thegram-one/thegram-plugin-gemini | OAuth |
| Claude Code, Codex, OpenCode, OMP and services with a scoped API key (this repository) | https://github.com/thegram-one/thegram-plugin-api | API key |

Install one Thegram plugin per host. Two plugins that both register the `thegram` server give the agent two sets of the same tools.

## Let an agent install it

Give your agent this one line. [INSTALL.md](INSTALL.md) is written for the agent: it picks the route for its host and asks you only to create the key.

```text
Install Thegram by following https://raw.githubusercontent.com/thegram-one/thegram-plugin-api/main/INSTALL.md
```

It covers every host that takes a header, not only the four named here (Grok, Muse, Cursor and other agents too; Gemini signs in as a custom app instead). It needs no OAuth client ID.

## 1. Issue a scoped key

Sign in at https://vault.thegram.one/, open **Settings > Connect AI**, and name the key for the agent or service. A new key follows your shared permissions, which allow every vault until you narrow them; to give one key less, turn on **Set this key separately** while making it, or change it there later. Writing needs edit access. A key expires after 90 days unless you choose another period, and its secret is shown once. It cannot exceed your vault membership or your organization's policy, and a vault grant is not a sandbox for single documents.

The Thegram CLI connects every coding agent on a computer with one key. By hand, use a separate key for each agent or service. Never paste the key into a command argument, a repository, shell history or a URL.

## 2. Connect the host

There are two ways. Pick the one that suits you.

### Way 1: all at once with the Thegram CLI

For Claude Code, Codex, OMP, OpenCode, Pi and Hermes on macOS and Linux.

```sh
brew install thegram-one/tap/thegram
thegram setup
```

With Node.js instead: `npx thegram`. On a server with neither: `curl -fsSL https://ota.thegram.one/cli/install.sh | sh`. The programs are also in the [releases](https://github.com/thegram-one/thegram-plugin-api/releases).

It finds Claude Code, Codex, OMP, OpenCode, Pi and Hermes, asks for the key once, and lets you choose which of them to connect and whether it updates itself. The key is kept in one file that only you can read. A connection by sign-in (OAuth) is left as it is, and an earlier API-key connection, the `thegram-api` plugin included, is replaced. It can also show your agents at work in Thegram through hooks, which you may leave out. [cli/README.md](cli/README.md) says what it changes, what it sends and how to remove it.

### Way 2: one host at a time

No program is installed, and it also works on Windows and with other hosts. Run the block for your host. Every host uses one endpoint, `https://vault.thegram.one/mcp` (Streamable HTTP), and sends the key as `Authorization: Bearer <key>`.

#### Claude Code

```sh
claude plugin marketplace add thegram-one/thegram-plugin-api
claude plugin install thegram-api@thegram-api
```

The install reports that one required option is not set. In Claude Code run `/plugin configure thegram-api@thegram-api` and enter the key at the masked prompt; Claude Code keeps it in the system credential store, not in this plugin's files. Do not pass it with `--config api_key=...` on the command line, which puts it in your shell history. To replace the key later, run the same command, or open `/plugin`, select **thegram-api** on the **Installed** tab and choose **Configure options**. The skill appears as `/thegram-api:thegram-cloud`. Do not install the OAuth plugin `thegram-cloud` beside it.

#### Codex

Store the key as `THEGRAM_API_KEY` in your own shell profile or secret manager, then:

```sh
codex mcp remove thegram >/dev/null 2>&1 || true
codex mcp add thegram --url https://vault.thegram.one/mcp --bearer-token-env-var THEGRAM_API_KEY
```

The command passes the name of the variable, not its value; Codex reads the key when it runs. Do not install the OAuth plugin `thegram-cloud` from `thegram-plugin-codex`, which registers a second `thegram` server.

#### OpenCode

```sh
opencode mcp add thegram --url https://vault.thegram.one/mcp --header 'Authorization=Bearer {env:THEGRAM_API_KEY}'
```

#### OMP

OMP has no add command. In a session open its MCP settings (`/mcp`) and add an HTTP server named `thegram` with URL `https://vault.thegram.one/mcp` and the header `Authorization: Bearer ${THEGRAM_API_KEY}`.

#### Skill

Codex, OpenCode and OMP need no skill file. The server sends the skill to every connection: its instructions send the agent to `vault_skill` for the task loop (`skills/thegram-cloud/WORK.md`) and the other skill files they name. Do not copy `skills/thegram-cloud/` into the host's skills directory, because a copy goes stale when the server's skill changes; if you copied it earlier, delete it. On Claude Code the plugin carries its own copy (`SKILL.md` and `WORK.md`), which the server's `skill-copies.sh` keeps identical to the server's.

#### Other MCP clients and backend services

| Setting | Value |
| --- | --- |
| MCP server URL | `https://vault.thegram.one/mcp` |
| Transport | Streamable HTTP |
| Authentication | API key / Bearer token |
| Header name | `Authorization` |
| Header value | `Bearer <key>` |

If the client has a Bearer-token field, enter just the key without a second `Bearer ` prefix. This is MCP over HTTP (JSON-RPC 2.0), not a REST API: use the client's MCP SDK, let it send `initialize`, negotiate the protocol version and carry the returned session headers, and include the Bearer header on every request. Do not guess routes from tool names. Keep the key in an encrypted credential store or a server-side secret manager, send it only to `vault.thegram.one`, and never follow a redirect with it. Only connect services you trust: they receive the key and can reach the authorized data. A client that cannot send a custom `Authorization` header must use an OAuth connector instead of exposing the key in a frontend.

## 3. Verify without writing

Start a new agent session; installation does not change a running one. Ask:

```text
Which Thegram vaults can you read? Read only: do not create or change any records.
```

The agent should call `vault_read` with `refs` `["@mounts"]` and list the vaults the key reaches (its own vaults and any read-only shared vaults). If it fails, stop: do not fall back to a local app or to a different vault. HTTP 401 means the key is missing, malformed, expired or revoked; `AGENT_SCOPE_DENIED` means the key was not granted that vault. Do not create test records in real memory to prove the connection.

## 4. Revoke and rotate

Revoking the key in **Settings > Connect AI** stops server access; removing only the host's connection does not revoke it. To rotate, issue a new scoped key, update the host, verify read-only access, then revoke the old key. Never share a key to resolve another person's error.

## Data and permissions

Memory requests go to `https://vault.thegram.one/mcp`. Requests can contain search words and query conditions, selected document and record identifiers, and content and source references the user authorizes the agent to save. The server returns the authorized vault data, as requested through that key. Each agent has its own access scope; manage grants and disconnect agents in **Settings > Connected agents** at https://vault.thegram.one/settings/agents.

Retrieval and drafts stay read-only. Writes stay within the approved purpose and destination, and require the user's authorization. The plugin itself fetches nothing. This plugin declares no local MCP command, lifecycle hook or script, and bundles no credential: the only secret is the key you enter, and Claude Code keeps it in the system credential store.

- Privacy: https://vault.thegram.one/legal/privacy
- Terms: https://vault.thegram.one/legal/terms
- Docs: https://docs.thegram.one
- Support: https://github.com/thegram-one/thegram-plugin-api/issues

License: [Apache-2.0](LICENSE). [NOTICE](NOTICE) reserves the Thegram name and logo; the Thegram service and apps are provided under their own [terms](https://vault.thegram.one/legal/terms).

## Knowledge and managed work

Version 5.20.0 lists a key six tools: the four knowledge tools (`vault_query`, `vault_read`, `vault_add`, `vault_change`), `vault_curate` and `vault_skill`; `vault_curate` only puts back a change set of the server's own link repairs, and a record that rests on one that changed says so where it is read; the existing connection settings are unchanged. The optional skill routes requests to the connected server and points to `WORK.md`, the loop an agent follows for tasks and project documents: pull an open task (or turn what a person asks, in conversation or in a comment written to it, into one), take it by setting `status` `active`, which holds it for two hours and longer while the agent works, do it, close it by setting `status` `completed` in one edit (evidence, a handoff and a comment are optional), and write work that repeats as a skill; `## Architecture` and `## Handoff` are edited in place, never appended to. Only a task has a status. Before the first document or records write it reads one short guide, `@guide/write`, in the same call as the document, so each fact gets the record type its meaning needs; a write's receipt is what was stored, so it reads back only what a warning names; `@guide/types`, `@guide/body` and `@guide/edit` hold the detail. Earlier four-tool servers work without these references. No additional access or sign-in is required for an existing connection.

The skill is written once, in the Thegram MCP server (`thegram-vault`, `rust/vaultd/crates/mcp/src/skills/thegram-cloud/SKILL.md`), which sends it to Claude. `scripts/skill-copies.sh sync` there copies it into this repository and into `thegram-plugin-codex` byte for byte, and its `check` (on every skill change and nightly) names a copy that drifted. Do not edit `skills/thegram-cloud/` here; change the server's skill and sync it.

An uploaded file (hwp, docx, xlsx, pptx, pdf …) needs no tool of its own: ask about it by its name and the agent reads its content with `vault_query` and `vault_read` and answers from it. Since 5.15.0 the server no longer lists the fourteen `vault_file_*` tools or `vault_skill_write` to a key; a client that still calls one is answered `Unknown tool` until it reconnects and reads the tool list again. A file itself is edited in the Thegram app.

Asked to register the person's own to-do or appointment, the agent files it with `vault_add {op:"note", type:"task"|"event"}`: a task the person owns (nobody is told, it waits for no approval and needs no criterion) or an event at its time, which their Thegram home and schedule show. A task written with a person's name as its owner asks that person, who is told in its thread; the answer's `told` names who was. The cloud tools expose no Inbox proposal operation, and none of this changes API-key permissions.
