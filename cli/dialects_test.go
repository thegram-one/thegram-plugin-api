package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEachAgentsHookIsReadInItsOwnWords(t *testing.T) {
	cases := map[string]struct {
		by, said string
		want     happening
	}{
		"Claude Code, unnamed": {"", `{"hook_event_name":"PostToolUse","session_id":"s","tool_name":"Read","cwd":"/w"}`,
			happening{Event: "PostToolUse", Session: "s", Tool: "Read", Place: "/w", Takes: true}},
		"Grok ends a turn": {"grok", `{"hookEventName":"stop","hook_event_name":"Stop","session_id":"s","cwd":"/w","reason":"end_turn"}`,
			happening{Event: "Stop", Session: "s", Place: "/w", Takes: true, By: "grok"}},
		"Grok closes": {"grok", `{"hook_event_name":"Stop","session_id":"s","reason":"shutdown"}`,
			happening{Event: "Interrupt", Session: "s", By: "grok"}},
		"Grok calls Thegram": {"grok", `{"hook_event_name":"PreToolUse","tool_name":"thegram__drive_read"}`,
			happening{Event: "PreToolUse", Tool: ownTool, By: "grok"}},
		"Cursor calls Thegram": {"cursor", `{"hook_event_name":"preToolUse","conversation_id":"c","tool_name":"MCP:drive_write"}`,
			happening{Event: "PreToolUse", Session: "c", Tool: ownTool, By: "cursor"}},
		"Cursor calls the tool before them": {"cursor", `{"hook_event_name":"preToolUse","conversation_id":"c","tool_name":"MCP:vault_drive"}`,
			happening{Event: "PreToolUse", Session: "c", Tool: ownTool, By: "cursor"}},
		"Cursor starts": {"cursor", `{"hook_event_name":"sessionStart","conversation_id":"c","workspace_roots":["/w","/x"]}`,
			happening{Event: "SessionStart", Session: "c", Place: "/w", Takes: true, By: "cursor"}},
		"Cursor takes a prompt": {"cursor", `{"hook_event_name":"beforeSubmitPrompt","conversation_id":"c"}`,
			happening{Event: "UserPromptSubmit", Session: "c", By: "cursor"}},
		"Cursor was stopped": {"cursor", `{"hook_event_name":"stop","conversation_id":"c","status":"aborted"}`,
			happening{Event: "Interrupt", Session: "c", By: "cursor"}},
		"Muse Code starts": {"muse", `{"hook_event_name":"SessionStart","session_id":"s","cwd":"/w"}`,
			happening{Event: "SessionStart", Session: "s", Place: "/w", Takes: true, By: "muse"}},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := readHook(each.by, strings.NewReader(each.said), 0); err != nil || got != each.want {
				t.Errorf("%+v %v, want %+v", got, err, each.want)
			}
		})
	}
}

func TestEachAgentIsAnsweredInItsOwnWords(t *testing.T) {
	stop, tool := happening{Event: "Stop"}, happening{Event: "PostToolUse"}
	cases := []struct {
		by    string
		heard happening
		want  string
	}{
		{"", stop, `{"decision":"block","reason":"hi"}`},
		{"", tool, `{"hookSpecificOutput":{"additionalContext":"hi","hookEventName":"PostToolUse"}}`},
		{"grok", stop, `{"hookSpecificOutput":{"additionalContext":"hi","hookEventName":"Stop"}}`},
		{"cursor", stop, `{"followup_message":"hi"}`},
		{"cursor", tool, `{"additional_context":"hi"}`},
		{"muse", stop, `{"decision":"block","reason":"hi"}`},
	}
	for _, each := range cases {
		if got, _ := json.Marshal(hookAnswer(each.by, each.heard, "hi")); string(got) != each.want {
			t.Errorf("%q at %s: %s, want %s", each.by, each.heard.Event, got, each.want)
		}
	}
}

func TestAHookFoundInClaudesSettingsDoesNotSpeakForAnotherAgent(t *testing.T) {
	grok, claude := &listening{agent: "grok"}, &listening{agent: "claude"}
	if grok.mine(happening{Event: "Stop"}) || !grok.mine(happening{Event: "Stop", By: "grok"}) || !claude.mine(happening{Event: "Stop"}) {
		t.Error("a hook reached the wrong connection")
	}
}

func TestConnectingCursorGrokAndMuseTellsThemAndLeavesNoTrace(t *testing.T) {
	user := t.TempDir()
	for name, value := range map[string]string{"HOME": user, "USERPROFILE": user, "XDG_CONFIG_HOME": "", "GROK_HOME": ""} {
		t.Setenv(name, value)
	}
	h := home{filepath.Join(user, ".thegram")}
	kept := map[string]string{
		cursorPath("hooks.json"):                        "{\n  \"version\": 1,\n  \"hooks\": {\n    \"stop\": [\n      {\n        \"command\": \"mine\"\n      }\n    ]\n  }\n}\n",
		filepath.Join(grokConfig(), "rules", "mine.md"): "Answer briefly.\n",
		musePath():             "{\n  \"schema_version\": 1,\n  \"theme\": \"x\"\n}\n",
		cursorPath("mcp.json"): "",
	}
	for path, held := range kept {
		if err := writeFile(path, []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	chosen := slices.DeleteFunc(slices.Clone(agents), func(each agent) bool { return dialects[each.id] == nil })
	for _, each := range chosen {
		for range 2 {
			if err := each.hook(h); err != nil {
				t.Fatal(each.id, err)
			}
			if each.id == "grok" {
				continue
			}
			if err := each.connect(h); err != nil {
				t.Fatal(each.id, err)
			}
			if state, err := each.state(h); err != nil || state != linked {
				t.Errorf("%s: %v %v", each.id, state, err)
			}
		}
	}
	if raw, _ := os.ReadFile(grokRule()); !strings.HasSuffix(strings.TrimSpace(string(raw)), guidance) || !strings.Contains(string(raw), "subagent") {
		t.Errorf("Grok, which reads no answer of a start hook, is told %q", raw)
	}
	var cursor struct {
		Hooks map[string][]map[string]any `json:"hooks"`
	}
	if err := readJSON(cursorPath("hooks.json"), &cursor); err != nil || len(cursor.Hooks["stop"]) != 2 || len(cursor.Hooks["sessionStart"]) != 1 {
		t.Fatalf("%v %v", cursor.Hooks, err)
	}
	if limit, given := cursor.Hooks["stop"][1]["loop_limit"]; !given || limit != nil {
		t.Errorf("Cursor stops asking after a few follow-ups: %v", cursor.Hooks["stop"][1])
	}
	for _, each := range chosen {
		if err := each.unhook(h); err != nil {
			t.Fatal(each.id, err)
		}
		if each.id == "grok" {
			continue
		}
		if err := each.disconnect(h); err != nil {
			t.Fatal(each.id, err)
		}
		if state, err := each.state(h); err != nil || state != unlinked {
			t.Errorf("%s stayed connected: %v %v", each.id, state, err)
		}
	}
	for path, held := range kept {
		raw, _ := os.ReadFile(path)
		if own := path == musePath() || path == cursorPath("mcp.json"); own && strings.Contains(string(raw), serverName) || !own && string(raw) != held {
			t.Errorf("%s: %s", path, raw)
		}
	}
	for _, path := range []string{grokRule(), grokHooks()} {
		if exists(path) {
			t.Errorf("%s was left", path)
		}
	}
}
