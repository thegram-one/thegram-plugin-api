package main

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func asking(id string) note {
	each := said(id)
	each.By, each.Person, each.Request, each.Text = "Roy", true, true, "Make it shorter"
	return each
}

func TestWhatACallDoesForThePerson(t *testing.T) {
	cases := map[string]deed{
		`{"params":{"name":"vault_change","arguments":{"op":"comment","action":"reply","thread":"ct_1","text":"x"}}}`:    {Answers: "ct_1"},
		`{"params":{"name":"vault_change","arguments":{"op":"comment","action":"resolve","thread":"ct_1"}}}`:             {},
		`{"params":{"name":"vault_add","arguments":{"op":"comment","path":"@mounts/v/Plan.gram","on":{"record":"t1"}}}}`: {Answers: "@mounts/v/Plan.gram#t1"},
		`{"params":{"name":"vault_change","arguments":{"op":"edit","path":"@mounts/v/Plan.gram"}}}`:                      {Writes: true},
		`{"params":{"name":"vault_read","arguments":{"refs":["@mounts"]}}}`:                                              {},
		`{"params":{"name":"vault_change","arguments":"broken"}}`:                                                        {},
	}
	for line, want := range cases {
		if got := deedOf([]byte(line)); got != want {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func TestAPersonIsAnsweredAtOnceAndToldWhatCameOfIt(t *testing.T) {
	reply := deed{Answers: "ct_1"}
	at := func() int64 { time.Sleep(time.Second); return time.Now().UnixMicro() }
	tool := func(a *activity, name string) string {
		a.hear(happening{At: at(), Event: "PreToolUse", Tool: name})
		return a.take(happening{At: at(), Event: "PostToolUse", Takes: true}).Owed
	}
	stop := func(a *activity) string { return a.take(happening{At: at(), Event: "Stop", Takes: true}).Owed }
	told := func(t *testing.T, r *reports, check func(a *activity)) {
		watched(t, r, func(a *activity) {
			a.hear(happening{At: at(), Event: "UserPromptSubmit"})
			r.write(asking("c1"))
			time.Sleep(beatEvery)
			if got := a.take(happening{At: at(), Event: "PostToolUse", Takes: true}); len(got.Notes) != 1 || got.Owed != "" {
				t.Fatalf("%+v", got)
			}
			check(a)
		})
	}
	t.Run("silent", func(t *testing.T) {
		told(t, &reports{}, func(a *activity) {
			if got := a.take(happening{At: at(), Event: "PostToolUse", Takes: true}).Owed; got != "" {
				t.Errorf("reminded by a call that began before the words came: %s", got)
			}
			if got := tool(a, "Edit"); !strings.Contains(got, "has no answer yet") || !strings.Contains(got, `"request_id":"a-c1"`) {
				t.Errorf("the next step said %q", got)
			}
			if got := tool(a, "Edit"); got != "" {
				t.Errorf("nagged: %s", got)
			}
			for range remindersMost {
				if got := stop(a); !strings.Contains(got, "has no answer yet") {
					t.Errorf("stopped with %q", got)
				}
			}
			if got := stop(a); got != "" {
				t.Errorf("held for ever: %s", got)
			}
		})
	})
	t.Run("words that are pushed in", func(t *testing.T) {
		r := &reports{}
		watched(t, r, func(a *activity) {
			a.push = func([]note) {}
			a.hear(happening{At: at(), Event: "UserPromptSubmit"})
			r.write(asking("c1"))
			time.Sleep(2 * beatEvery)
			if got := tool(a, "Edit"); got != "" {
				t.Errorf("reminded before it could read them: %s", got)
			}
			a.hear(happening{At: at(), Event: "PreToolUse", Tool: "Edit"})
			if got := tool(a, "Read"); !strings.Contains(got, "has no answer yet") {
				t.Errorf("the step after said %q", got)
			}
		})
	})
	t.Run("answers, works, and says what changed", func(t *testing.T) {
		told(t, &reports{}, func(a *activity) {
			a.did(reply, true)
			if got := tool(a, "Edit"); got != "" {
				t.Errorf("reminded although it answered: %s", got)
			}
			if got := stop(a); !strings.Contains(got, "not what came of it") || !strings.Contains(got, `"request_id":"done-c1"`) {
				t.Errorf("stopped with %q", got)
			}
			time.Sleep(time.Second)
			a.did(reply, true)
			if got := stop(a); got != "" {
				t.Errorf("asked again after the last word: %s", got)
			}
		})
	})
	t.Run("answers once, when it is done", func(t *testing.T) {
		told(t, &reports{}, func(a *activity) {
			tool(a, "Edit")
			a.did(reply, true)
			if tool(a, "Read"); stop(a) != "" {
				t.Error("one answer after the work was not enough")
			}
		})
	})
	t.Run("the answer was refused", func(t *testing.T) {
		told(t, &reports{}, func(a *activity) {
			a.did(reply, true)
			a.did(reply, false)
			if got := stop(a); !strings.Contains(got, "has no answer yet") {
				t.Errorf("stopped with %q", got)
			}
			a.did(reply, true)
			a.did(reply, true)
			a.did(reply, false)
			if got := stop(a); got != "" {
				t.Errorf("an answer that arrived was forgotten: %s", got)
			}
		})
	})
	synctest.Test(t, func(t *testing.T) {
		a := newActivity(nil)
		takenBack := asking("c3")
		takenBack.Thread = ""
		a.lend([]note{said("c2"), takenBack})
		if got := a.owes(true); got != "" {
			t.Errorf("another agent, or a word without a thread, is owed an answer: %s", got)
		}
	})
}
