package main

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"unicode"
)

var dialects = map[string][]string{
	"grok":   {"PostToolUse", "PostToolUseFailure", "Stop"},
	"cursor": {"SessionStart", "PostToolUse", "PostToolUseFailure", "Stop"},
	"muse":   {"SessionStart", "UserPromptSubmit", "PostToolUse", "PostToolUseFailure", "Stop"},
}

var ownEvents = map[string]string{
	"BeforeSubmitPrompt": "UserPromptSubmit",
	"Notification":       "PermissionRequest",
	"StopCancelled":      "Interrupt",
}

type hookInput struct {
	happening
	EventName string   `json:"hookEventName"`
	Thread    string   `json:"conversation_id"`
	Places    []string `json:"workspace_roots"`
	Status    string   `json:"status"`
	Reason    string   `json:"reason"`
}

func readHook(by string, in io.Reader, at int64) (happening, error) {
	said := hookInput{happening: happening{At: at}}
	if err := json.NewDecoder(in).Decode(&said); err != nil {
		return happening{}, err
	}
	heard := said.happening
	speaks, known := dialects[by]
	if !known {
		heard.By, heard.Takes = "", true
		return heard, nil
	}
	heard.By = by
	if heard.Event == "" {
		heard.Event = said.EventName
	}
	if name := []rune(heard.Event); len(name) > 0 {
		heard.Event = string(unicode.ToUpper(name[0])) + string(name[1:])
	}
	if ours := ownEvents[heard.Event]; ours != "" {
		heard.Event = ours
	}
	if heard.Session == "" {
		heard.Session = said.Thread
	}
	if heard.Place == "" && len(said.Places) > 0 {
		heard.Place = said.Places[0]
	}
	if strings.HasPrefix(heard.Tool, serverName) || strings.HasPrefix(heard.Tool, "MCP:drive_") || strings.HasPrefix(heard.Tool, "MCP:vault_") {
		heard.Tool = ownTool
	}
	if heard.Event == "Stop" && (by == "grok" && said.Reason != "end_turn" || by == "cursor" && said.Status != "completed") {
		heard.Event = "Interrupt"
	}
	heard.Takes = slices.Contains(speaks, heard.Event)
	return heard, nil
}

func hookAnswer(by string, heard happening, text string) any {
	switch stops := heard.asks(); {
	case by == "cursor" && stops:
		return map[string]string{"followup_message": text}
	case by == "cursor":
		return map[string]string{"additional_context": text}
	case stops && by != "grok":
		return map[string]string{"decision": "block", "reason": text}
	}
	return map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": heard.Event, "additionalContext": text}}
}
