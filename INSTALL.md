# Install Thegram (instructions for AI agents)

You are an AI agent and a person asked you to connect to Thegram, their AI knowledge base. This file is the whole procedure. Run the checks and commands yourself. Ask the person only for what only they can do: sign in, create an API key, keep it in their environment and approve host prompts.

The same steps are in Thegram under **Settings → Connect AI** and at https://thegram.one/install/.

## 0. Pick the route

Thegram has two ways in. Choose by what you are.

| You are | Route |
| --- | --- |
| Claude (claude.ai, Claude Desktop) | Official plugin, sign in with the person's Thegram account: https://github.com/thegram-one/thegram-plugin |
| Claude Code with a browser | Official plugin, sign in. In a session run `/plugin install thegram-cloud --marketplace thegram-one/thegram-plugin`, then `/mcp`, select `thegram` and choose **Authenticate** (OAuth; no API key). Details: https://github.com/thegram-one/thegram-plugin |
| ChatGPT | Official plugin, sign in: https://thegram.one/install/chatgpt.md |
| Codex with a browser | Official plugin, sign in: `codex plugin marketplace add thegram-one/thegram-plugin-codex`, `codex plugin add thegram-cloud@thegram-cloud`, then `codex mcp login thegram` (OAuth; no API key). Details: https://github.com/thegram-one/thegram-plugin-codex |
| Gemini (the Gemini app) | Custom app, sign in; no API key, client ID or secret. The person opens https://gemini.google.com/customize/connectors, chooses **Create custom app**, enters `https://vault.thegram.one/mcp` as the MCP server URL with the client ID and secret left empty, connects, signs in to Thegram and authorizes. Details: https://thegram.one/install/#gemini |
| Anything else: OpenCode, OMP, Pi, Hermes, Cursor, Grok, Muse or any other coding agent, assistant or service. Also Claude Code or Codex on a machine with no browser. | **Continue here: scoped API key.** |

On the official-plugin route stop and follow that README. Do not add this route beside it: two registrations of the `thegram` server give you two copies of the same tools.

This route has no OAuth client ID, client secret, redirect URL or app registration. Do not look for one, ask the person for one or invent one. A connector form that only offers those fields and no header, API key or Bearer token field cannot use this route: tell the person which host it is and that it needs the official plugin or a host that accepts a header.

The API key route has two ways. Tell the person about both and let them choose; without an answer, take way 2.

| | Way 1: the Thegram CLI, section 3 | Way 2: by hand, section 4 |
| --- | --- | --- |
| Connects | every agent the person picks on this computer, at once | only you |
| Works with | Claude Code, Codex, OMP, OpenCode, Pi and Hermes, on macOS and Linux | every host that takes a header, on Windows too |
| API key | one for all of them, with the same permissions | one per agent |
| Installs | a small program that can update itself | no program |

## 1. Ask the person for an API key

The person has only sent you this link, so they have no key for you yet: ask for it now, before you change anything. Only the person can do this. Do not read credentials from unrelated agent installations, browser profiles or other apps.

Ask them to open https://vault.thegram.one/, sign in, go to **Settings → Connect AI** and create an API key for you:

- Way 1: name it for the computer (for example `My laptop`). Way 2: name it for you (for example `OpenCode on my laptop`), one key per agent or service.
- Leave its access as it is. The key follows the person's shared permissions, which allow every vault until they narrow them, so you can save where they ask you to. To give this key less, they turn on **Set this key separately** while making it, or change it in **Connect AI** later.
- The secret is shown once, so they copy it then.

A key never exceeds the person's vault membership or their organization's policy, and it expires on the date shown when it is made.

## 2. Keep the key in the environment

The key is a password. Never print it, put it in a command argument, a URL, a repository, shell history or a committed file.

The person stores it as `THEGRAM_API_KEY` in their own shell profile or secret manager, in their own terminal. This puts it in the current session without echoing it:

```sh
read -rs THEGRAM_API_KEY && export THEGRAM_API_KEY
```

For later sessions they add `export THEGRAM_API_KEY=…` to their own profile themselves. The commands below pass the name of the variable, never its value.

## 3. Way 1: connect with the Thegram CLI

It finds the coding agents on the computer, connects the chosen ones and keeps itself up to date. An agent that is connected by sign-in (OAuth) is left as it is unless it is named in `--agents`. It adds hooks that show the agent at work in Thegram: tell the person, and pass `--hooks off` if they do not want them. What it does and sends: [cli/README.md](cli/README.md).

Ask the person which agents to connect and whether the CLI may update itself, then run this with the key in the environment (section 2) and their answers:

```sh
brew install thegram-one/tap/thegram
thegram setup --agents claude,codex --auto-update on
```

With Node.js instead:

```sh
npx -y thegram setup --agents claude,codex --auto-update on
```

With neither:

```sh
curl -fsSL https://ota.thegram.one/cli/install.sh | sh -s -- --agents claude,codex --auto-update on
```

`--agents` takes `claude`, `codex`, `omp`, `opencode`, `pi`, `hermes` or `all`; `--auto-update` and `--hooks` take `on` or `off`. The person can also run `thegram setup` in their own terminal: it asks for the key at a masked prompt and lets them choose.

The CLI keeps the key itself, so `THEGRAM_API_KEY` is not needed afterwards. `~/.thegram/bin/thegram status` shows what is connected. Go on to section 6.

## 4. Way 2: connect by hand

Every host uses one endpoint, `https://vault.thegram.one/mcp` (Streamable HTTP), and sends the key as `Authorization: Bearer <key>`. Run the block for the host you are. Remove an old manually added `thegram` server first and keep unrelated servers and plugins.

### Claude Code with no browser

```sh
claude mcp remove --scope user thegram >/dev/null 2>&1 || true
claude plugin marketplace add thegram-one/thegram-plugin-api || claude plugin marketplace update thegram-api
claude plugin install thegram-api@thegram-api
```

Then the person runs `/plugin configure thegram-api@thegram-api` in Claude Code and enters the key at the masked prompt; Claude Code keeps it in the system credential store. Never pass it with `--config`. Do not install the OAuth plugin `thegram-cloud` beside it.

### Codex with no browser

```sh
codex mcp remove thegram >/dev/null 2>&1 || true
codex mcp add thegram --url https://vault.thegram.one/mcp --bearer-token-env-var THEGRAM_API_KEY
```

Do not install the OAuth plugin `thegram-cloud` from `thegram-plugin-codex` beside it.

### OpenCode

```sh
opencode mcp add thegram --url https://vault.thegram.one/mcp --header 'Authorization=Bearer {env:THEGRAM_API_KEY}'
```

### OMP

OMP has no add command; it reads servers from `~/.omp/agent/mcp.json` (or the project's `.omp/mcp.json`). A header value that starts with `!` is run as a shell command, so this reads the key from the environment and keeps it out of the file:

```json
{
  "mcpServers": {
    "thegram": {
      "type": "http",
      "url": "https://vault.thegram.one/mcp",
      "headers": { "Authorization": "!printf 'Bearer %s' \"$THEGRAM_API_KEY\"" }
    }
  }
}
```

Merge it into the existing file; do not replace the other servers.

### Cursor

Add this server to `~/.cursor/mcp.json` (or the project's `.cursor/mcp.json`). `${env:THEGRAM_API_KEY}` is that file's own syntax for an environment variable, so the key stays out of the file:

```json
{
  "mcpServers": {
    "thegram": {
      "url": "https://vault.thegram.one/mcp",
      "headers": { "Authorization": "Bearer ${env:THEGRAM_API_KEY}" }
    }
  }
}
```

Merge it into the existing file; do not replace the other servers.

### Any other host: Grok, Muse, other agents and services

Use the host's own documented way to add a remote MCP server by URL with a custom header, and enter:

| Setting | Value |
| --- | --- |
| MCP server URL | `https://vault.thegram.one/mcp` |
| Transport | Streamable HTTP |
| Authentication | API key / Bearer token |
| Header name | `Authorization` |
| Header value | `Bearer <key>` |

If the host has a Bearer-token field, enter only the key, without a second `Bearer ` prefix. Let the person type the key into the host's own secret field or credential prompt. If the only way the host takes a key is a command argument or a plain-text file, tell the person and let them decide; do not do it for them. A host that cannot send a custom `Authorization` header cannot use this route.

This is MCP over HTTP (JSON-RPC 2.0), not a REST API: use the host's MCP client, let it send `initialize` and carry the returned session headers, and send the Bearer header on every request. Send the key only to `vault.thegram.one` and never follow a redirect with it.

## 5. Skill: nothing to install

The server sends the skill to every connection: its instructions send you to `vault_skill` for the task loop (`skills/thegram-cloud/WORK.md`) and the other skill files they name. Do not copy skill files into the host's skills directory: a copy goes stale when the server's skill changes. If an earlier setup copied `skills/thegram-cloud/`, delete that folder. The Claude Code plugin in section 4 carries its own copy and needs nothing from you.

## 6. Verify and finish

Installation does not change a running session: start a new one. Then call `vault_read` with `refs: ["@mounts"]`. It lists the vaults the key reaches, its own and any read-only shared ones.

If it fails, stop. Do not fall back to a local app or to a different vault, and do not create test records in the person's real memory to prove the connection.

- HTTP 401: the key is missing, malformed, expired or revoked. The person makes a new one in **Settings → Connect AI**.
- `AGENT_SCOPE_DENIED`: the key was not granted that vault. Name the vault and let the person change the grant; do not retry unchanged.

Tell the person which vaults and access level are connected and that revoking the key in Thegram stops future use. A good first question is: “What does Thegram know about this project?”

## 7. Rotate or revoke

Revoking the key in Thegram stops server access; removing only the host's server entry does not. To rotate, the person makes a new key, you update the host, verify read-only access, and then they revoke the old key. Never share a key to resolve another person's error.

## More

- People: https://thegram.one/install/
- Plugin and key details: [README.md](README.md)
- Docs: https://docs.thegram.one
- Support: https://github.com/thegram-one/thegram-plugin-api/issues
