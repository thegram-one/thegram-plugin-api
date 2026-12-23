package main

import (
	"encoding/json"
	"time"
)

const (
	toolCall   = "tools/call"
	ownTool    = "mcp__thegram"
	followRest = 2 * time.Minute
)

// follow stands in for the hooks of an agent that has none: its calls to Thegram show it at work, and their answers bring it the comments.
func (r *relay) follow() {
	r.followed = newActivity(r.report)
	r.followed.hears, r.followed.rests = true, followRest
	r.followed.reminds, r.did = true, r.followed.didIn
	r.closing = r.followed.start()
}

func (a *activity) tellIn(body []byte) []byte {
	return a.putIn(a.take(happening{At: time.Now().UnixMicro(), Event: "PostToolUse", Takes: true}), body)
}

func (a *activity) putIn(said answered, body []byte) []byte {
	text := stopText(said)
	if text == "" {
		return body
	}
	if told, err := withText(body, text); err == nil {
		return told
	}
	a.keep(said.Notes)
	return body
}

func withText(body []byte, text string) ([]byte, error) {
	var answer, result map[string]json.RawMessage
	var content []json.RawMessage
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(answer["result"], &result); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(result["content"], &content); err != nil {
		return nil, err
	}
	block, err := json.Marshal(map[string]string{"type": "text", "text": text})
	if err != nil {
		return nil, err
	}
	if result["content"], err = json.Marshal(append(content, block)); err != nil {
		return nil, err
	}
	if answer["result"], err = json.Marshal(result); err != nil {
		return nil, err
	}
	return json.Marshal(answer)
}
