package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

const remindersMost = 2

// A debt is a person's request the agent has read. The person sees only what is written in its thread:
// first that the agent is on it, and at the end what changed.
type debt struct {
	note
	steps    int
	answered int64
	before   int64
	nudged   bool
	urged    int
}

// A deed is what one call to Thegram does for the person at the other end.
type deed struct {
	Answers string `json:"answers,omitempty"`
	Writes  bool   `json:"writes,omitempty"`
}

func deedOf(line []byte) deed {
	var sent struct {
		Params struct {
			Name      string `json:"name"`
			Arguments struct {
				Op     string `json:"op"`
				Action string `json:"action"`
				Thread string `json:"thread"`
				Path   string `json:"path"`
				On     struct {
					Record string `json:"record"`
				} `json:"on"`
			} `json:"arguments"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &sent) != nil {
		return deed{}
	}
	switch name, said := sent.Params.Name, sent.Params.Arguments; {
	case name != "vault_add" && name != "vault_change":
		return deed{}
	case said.Op != "comment":
		return deed{Writes: true}
	case said.Action == "reply":
		return deed{Answers: said.Thread}
	case name == "vault_add" && said.On.Record != "":
		return deed{Answers: said.Path + "#" + said.On.Record}
	}
	return deed{}
}

// did takes note of a call as it goes out, and with stored false that it came to nothing.
func (a *activity) did(what deed, stored bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().UnixMicro()
	if what.Writes && stored {
		a.worked = now
	}
	for _, each := range a.owed {
		if what.Answers == "" || each.Thread != what.Answers && each.Ref != what.Answers {
			continue
		}
		if stored {
			each.before, each.answered = each.answered, now
		} else {
			each.answered = each.before
		}
	}
}

// didIn is for a relay whose calls all come from the one conversation it reports.
func (a *activity) didIn(_ string, what deed, stored bool) { a.did(what, stored) }

// lend takes note of what a person asked. A word without a thread, such as a task that was taken back, is to be followed and has nobody to answer.
func (a *activity) lend(notes []note) {
	for _, each := range notes {
		if each.Request && each.Thread != "" {
			a.owed = append(a.owed, &debt{note: each})
		}
	}
}

// owes says whom the agent still has to answer: once in the step after the words came, and when it stops.
func (a *activity) owes(stops bool) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var unanswered, untold []string
	// Words that are pushed in arrive while the model is already at its next call: it reads them only after that one.
	unread := 0
	if a.push != nil {
		unread = 1
	}
	a.owed = slices.DeleteFunc(a.owed, func(each *debt) bool {
		waits, unfinished := each.answered == 0, a.worked > each.answered
		switch {
		case !stops && waits && !each.nudged && each.steps > unread:
			each.nudged = true
			unanswered = append(unanswered, each.line("a-"))
		case !stops:
		case !waits && !unfinished || each.urged >= remindersMost:
			return true
		case waits:
			each.urged++
			unanswered = append(unanswered, each.line("a-"))
		default:
			each.urged++
			untold = append(untold, each.line("done-"))
		}
		return false
	})
	return strings.Join(slices.DeleteFunc([]string{
		listed("A person wrote to this session and has no answer yet:", unanswered, "Answer now in one line: what you do about it, or what changed if it is done."),
		listed("This person was told what you would do, not what came of it:", untold, "Say in one line what changed, or what is still missing."),
	}, func(part string) bool { return part == "" }), "\n\n")
}

func listed(head string, lines []string, tail string) string {
	if len(lines) == 0 {
		return ""
	}
	return head + "\n" + strings.Join(lines, "\n") + "\n" + tail
}

func (d *debt) line(id string) string {
	return fmt.Sprintf("- %s: %q\n  To answer: vault_change %s", d.By, d.Text, d.reply(id))
}

func (n note) reply(id string) string {
	raw, _ := json.Marshal(map[string]string{"op": "comment", "path": n.Path, "action": "reply", "thread": n.Thread, "request_id": id + n.ID, "text": "…"})
	return string(raw)
}

func refusedCall(body []byte) bool {
	var said struct {
		Error  json.RawMessage `json:"error"`
		Result struct {
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	return json.Unmarshal(body, &said) != nil || len(said.Error) > 0 || said.Result.IsError
}
