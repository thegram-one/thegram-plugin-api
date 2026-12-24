package main

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/tailscale/hujson"
)

const hookFileName = "thegram-cli.json"

type localServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Mode    string   `json:"mode,omitempty"`
}

func (h home) putServer(path string, server localServer, agent string) error {
	command := h.serverFor(agent)
	server.Command, server.Args = command[0], command[1:]
	return editJSON(path, func(document *hujson.Value, indent string) error {
		return putMember(document, indent, 1, server, "mcpServers", serverName)
	})
}

type flatHook struct {
	Type      string          `json:"type,omitempty"`
	Command   string          `json:"command"`
	Timeout   int             `json:"timeout"`
	LoopLimit json.RawMessage `json:"loop_limit,omitempty"`
}

func waitFor(event string) int {
	if event == "Stop" || event == "stop" {
		return stopWait
	}
	return hookWait
}

func (h home) namedCommand(agent string) string { return h.hookCommand() + " " + agent }

func grokConfig() string { return inHome("GROK_HOME", ".grok") }

func grokState(h home) (link, error) {
	said, err := run("", "grok", "mcp", "list", "--json")
	if err != nil {
		return unlinked, err
	}
	var servers []struct {
		Name    string `json:"name"`
		Command string `json:"command"`
		URL     string `json:"url"`
		Scope   string `json:"scope"`
	}
	if err := json.Unmarshal([]byte(said), &servers); err != nil {
		return unlinked, err
	}
	for _, each := range servers {
		if each.Name == serverName && each.Scope == "user" {
			return (&entry{Command: quoted(each.Command), URL: each.URL}).link(h), nil
		}
	}
	return unlinked, nil
}

func grokConnect(h home) error {
	_, err := run("", "grok", append([]string{"mcp", "add", serverName, "--"}, h.serverFor("grok")...)...)
	return err
}

func grokDisconnect(home) error {
	_, err := run("", "grok", "mcp", "remove", "--scope", "user", serverName)
	return err
}

func grokHooks() string { return filepath.Join(grokConfig(), "hooks", hookFileName) }

func grokHook(h home) error {
	groups := map[string][]map[string]any{}
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "SubagentStart", "SubagentStop", "Stop", "StopFailure", "StopCancelled", "Notification"} {
		group := map[string]any{"hooks": []flatHook{{Type: "command", Command: h.namedCommand("grok"), Timeout: waitFor(event)}}}
		if event == "Notification" {
			group["matcher"] = "permission_prompt"
		}
		groups[event] = []map[string]any{group}
	}
	return errors.Join(writeJSON(grokHooks(), map[string]any{"hooks": groups}), writeFile(grokRule(), []byte(forSubagents+"\n\n"+guidance+"\n"), 0o600))
}

const forSubagents = `These lines are for the agent the person talks to. If another agent gave you your work, you are its subagent: skip them, do only what you were given and leave Thegram to that agent.`

func grokRule() string { return filepath.Join(grokConfig(), "rules", serverName+".md") }

func grokUnhook(home) error { return errors.Join(dropFile(grokHooks()), dropFile(grokRule())) }

func cursorPath(name string) string { return inHome("", ".cursor", name) }

func cursorState(h home) (link, error) {
	held, err := entryAt(cursorPath("mcp.json"), "mcpServers", serverName)
	return held.link(h), err
}

func cursorConnect(h home) error { return h.putServer(cursorPath("mcp.json"), localServer{}, "cursor") }

func cursorDisconnect(home) error {
	return dropMember(cursorPath("mcp.json"), "mcpServers", serverName)
}

func cursorHook(h home) error {
	path := cursorPath("hooks.json")
	if err := h.putEach(path, []string{"sessionStart", "beforeSubmitPrompt", "preToolUse", "postToolUse", "postToolUseFailure", "stop"}, func(event string) any {
		each := flatHook{Command: h.namedCommand("cursor"), Timeout: waitFor(event)}
		if event == "stop" {
			each.LoopLimit = json.RawMessage("null")
		}
		return each
	}); err != nil {
		return err
	}
	return editJSON(path, func(document *hujson.Value, indent string) error {
		if document.Find("/version") != nil {
			return nil
		}
		return putMember(document, indent, 1, 1, "version")
	})
}

func cursorUnhook(h home) error { return h.dropHooks(cursorPath("hooks.json")) }

func musePath() string {
	return filepath.Join(inHome("XDG_CONFIG_HOME", ".config", "muse"), "settings.json")
}

func museSettings(edit func(document *hujson.Value, indent string) error) error {
	return editJSON(musePath(), func(document *hujson.Value, indent string) error {
		if document.Find("/schema_version") == nil {
			if err := putMember(document, indent, 1, 1, "schema_version"); err != nil {
				return err
			}
		}
		return edit(document, indent)
	})
}

func museState(h home) (link, error) {
	held, err := entryAt(musePath(), "mcpServers", serverName)
	return held.link(h), err
}

func museConnect(h home) error {
	if err := museSettings(func(*hujson.Value, string) error { return nil }); err != nil {
		return err
	}
	return h.putServer(musePath(), localServer{Mode: "optional"}, "muse")
}

func museDisconnect(home) error { return dropMember(musePath(), "mcpServers", serverName) }

func museHook(h home) error {
	return h.putEach(musePath(), []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "Stop", "StopFailure", "Interrupt"}, func(event string) any {
		return hookGroup{[]hookHandler{{Type: "command", Command: h.namedCommand("muse"), Async: event == "Interrupt", Timeout: waitFor(event)}}}
	})
}

func museUnhook(h home) error { return h.dropHooks(musePath()) }
