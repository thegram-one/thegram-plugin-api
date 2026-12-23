# Install Thegram (instructions for AI agents)

You are an AI agent and a person asked you to connect to Thegram, their AI knowledge base. This file is the whole procedure. Run the checks and commands yourself. Ask the person only for what only they can do: sign in, create an API key, keep it in their environment and approve host prompts.

The same steps are in Thegram under **Settings → Connect AI** and at https://thegram.one/install/.

## 0. Pick the route

| You are | Route |
| --- | --- |
| ChatGPT | Sign in, nothing to update: https://thegram.one/install/chatgpt.md |
| Claude (claude.ai, Claude Desktop) | Sign in, nothing to update: https://thegram.one/install/#claude |
| Gemini (the Gemini app) | Custom app, sign in; no API key, client ID or secret: https://thegram.one/install/#gemini |
| Claude Code, Codex, OMP, OpenCode, Pi or Hermes on macOS, Linux (WSL included) or Windows | **The Thegram program: sections 1 to 3.** One command, for installing and for updating |
| Anything else: Cursor, Grok, Muse, any other assistant or service | **By hand with an API key: sections 1, 2 and 4** |

On a sign-in route stop here and follow that page.

The six agents in the table have one way only. Do not use a plugin, a marketplace or an `mcp add` command for them: two registrations of the `thegram` server give you two copies of the same tools. The program replaces an earlier plugin, sign-in or server entry of the agents the person picks.

There is no OAuth client ID, client secret, redirect URL or app registration for an API key. Do not look for one, ask the person for one or invent one. A connector form that only offers those fields cannot use a key: tell the person which host it is and that it needs one that accepts a header.

## 1. Ask the person for an API key

The person has only sent you this link, so they have no key for you yet: ask for it now, before you change anything. Skip this and section 2 when `~/.thegram/bin/thegram status` says a key is in use. Only the person can do this. Do not read credentials from unrelated agent installations, browser profiles or other apps.

Ask them to open https://vault.thegram.one/, sign in, go to **Settings → Connect AI** and create an API key for you:

- For the program: name it for the computer (for example `My laptop`); one key serves every agent on it. By hand: name it for the app (for example `Cursor on my laptop`).
- Leave its access as it is. The key follows the person's shared permissions, which allow every vault until they narrow them, so you can save where they ask you to. To give this key less, they turn on **Set this key separately** while making it, or change it in **Connect AI** later.
- The secret is shown once, so they copy it then.

A key never exceeds the person's vault membership or their organization's policy, and it expires on the date shown when it is made.

## 2. Keep the key in the environment

The key is a password. Never print it, put it in a command argument, a URL, a repository, shell history or a committed file.

The person stores it as `THEGRAM_API_KEY` in their own shell profile or secret manager, in their own terminal. This puts it in the current session without echoing it:

```sh
read -rs THEGRAM_API_KEY && export THEGRAM_API_KEY
```

In PowerShell:

```powershell
$env:THEGRAM_API_KEY = [Net.NetworkCredential]::new('', (Read-Host -AsSecureString)).Password
```

The program keeps the key itself, so the variable is needed only once. An app you connect by hand needs it in later sessions too: the person adds `export THEGRAM_API_KEY=…` to their own profile.

## 3. The Thegram program: install and update

The simplest way is that the person runs one of these in their own terminal. It asks for the key at a masked prompt and lets them choose. It is the same command for a first install and for an update. On macOS and Linux Homebrew comes first; without Homebrew use npx, without either use sh. On Windows use PowerShell, or npx.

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

When you run it yourself it cannot ask. Ask the person first which agents to connect, whether the program may update itself, and whether it may show them their agents at work in Thegram (it adds hooks for that). Then run one of these with the key in the environment (section 2) and their answers:

```sh
brew update && brew install thegram-one/tap/thegram && thegram setup --agents claude,codex --auto-update on
npx -y thegram@latest setup --agents claude,codex --auto-update on
curl -fsSL https://ota.thegram.one/cli/install.sh | sh -s -- --agents claude,codex --auto-update on
```

In PowerShell the list is quoted, because a bare comma makes two arguments:

```powershell
& ([scriptblock]::Create((irm https://ota.thegram.one/cli/install.ps1))) --agents 'claude,codex' --auto-update on
```

`--agents` takes `claude`, `codex`, `omp`, `opencode`, `pi`, `hermes` or `all`. Name every agent the person uses: one that is connected and left out is disconnected. `all` leaves an agent connected by sign-in as it is; name that agent to move it to the program. `--auto-update` and `--hooks` take `on` or `off`; hooks are on unless you say off.

To update only: `~/.thegram/bin/thegram update`. To see what is connected: `~/.thegram/bin/thegram status`. On Windows the program is `%USERPROFILE%\.thegram\bin\thegram.exe`. What the program changes and sends: [cli/README.md](cli/README.md). Go on to section 5.

## 4. By hand: Cursor, Grok, Muse and other hosts

There is one endpoint, `https://vault.thegram.one/mcp` (Streamable HTTP), and the key goes as `Authorization: Bearer <key>`. Use the host's own documented way to add a remote MCP server by URL with a custom header, and enter:

| Setting | Value |
| --- | --- |
| MCP server URL | `https://vault.thegram.one/mcp` |
| Transport | Streamable HTTP |
| Authentication | API key / Bearer token |
| Header name | `Authorization` |
| Header value | `Bearer <key>` |

If the host has a Bearer-token field, enter only the key, without a second `Bearer ` prefix. Let the person type the key into the host's own secret field or credential prompt. If the only way the host takes a key is a command argument or a plain-text file, tell the person and let them decide; do not do it for them. A host that cannot send a custom `Authorization` header cannot use this route.

Cursor reads `~/.cursor/mcp.json` (or the project's `.cursor/mcp.json`). `${env:THEGRAM_API_KEY}` is that file's own syntax for an environment variable, so the key stays out of the file. Merge this into it; do not replace the other servers:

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

This is MCP over HTTP (JSON-RPC 2.0), not a REST API: use the host's MCP client, let it send `initialize` and carry the returned session headers, and send the Bearer header on every request. Send the key only to `vault.thegram.one` and never follow a redirect with it. Once connected, there is nothing to update.

## 5. Skill: nothing to install

The server sends the skill to every connection: its instructions send you to `vault_skill` for the task loop (`skills/thegram-cloud/WORK.md`) and the other skill files they name. Do not copy skill files into the host's skills directory: a copy goes stale when the server's skill changes. If an earlier setup copied `skills/thegram-cloud/`, delete that folder.

## 6. Verify and finish

Installation does not change a running session: start a new one. In Codex the person approves the hooks once in `/hooks`. Then call `vault_read` with `refs: ["@mounts"]`. It lists the vaults the key reaches, its own and any read-only shared ones.

If it fails, stop. Do not fall back to a local app or to a different vault, and do not create test records in the person's real memory to prove the connection.

- HTTP 401: the key is missing, malformed, expired or revoked. The person makes a new one in **Settings → Connect AI** and enters it with `~/.thegram/bin/thegram key`, or in the app you connected by hand.
- `AGENT_SCOPE_DENIED`: the key was not granted that vault. Name the vault and let the person change the grant; do not retry unchanged.

Tell the person which vaults and access level are connected and that revoking the key in Thegram stops future use. A good first question is: “What does Thegram know about this project?”

## 7. Rotate or revoke

Revoking the key in Thegram stops server access; removing only the host's server entry does not. To rotate, the person makes a new key and enters it with `~/.thegram/bin/thegram key` (or you update the app connected by hand), you verify read-only access, and then they revoke the old key. Never share a key to resolve another person's error.

## More

- People: https://thegram.one/install/
- Plugin and key details: [README.md](README.md)
- Docs: https://docs.thegram.one
- Support: https://github.com/thegram-one/thegram-plugin-api/issues
