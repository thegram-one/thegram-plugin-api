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

func (r *relay) follow() {
	r.followed = newActivity(r.report)
	r.followed.hears, r.followed.rests = true, followRest
	r.closing = r.followed.start()
}

func (a *activity) saw(event string) {
	a.hear(happening{At: time.Now().UnixMicro(), Event: event, Tool: ownTool})
}

func (a *activity) tellIn(body []byte) []byte {
	notes := a.hand()
	if len(notes) == 0 {
		return body
	}
	told, err := withText(body, talkText(notes))
	a.passed(notes, err == nil)
	if err != nil {
		return body
	}
	return told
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
