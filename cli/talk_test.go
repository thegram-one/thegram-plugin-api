package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func said(id string) note {
	return note{ID: id, Path: "@mounts/v/Plan.gram", Ref: "@mounts/v/Plan.gram#t1", Title: "Fix the search", Thread: "ct_1", By: "Codex · Roy", Text: "Look at the \"index\" first"}
}

func ids(notes []note) []string {
	named := make([]string, len(notes))
	for at, each := range notes {
		named[at] = each.ID
	}
	return named
}

func (r *reports) write(notes ...note) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mail = append(r.mail, notes...)
}

func (r *reports) left() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.mail)
}

func TestACommentIsHandedOverOnceAndThenAcknowledged(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		tool := func(at int64, takes bool, helper string) []string {
			return ids(a.take(happening{At: at, Event: "PostToolUse", Tool: "Read", Takes: takes, Helper: helper}).Notes)
		}
		a.hear(happening{At: 1, Event: "PreToolUse", Tool: "mcp__thegram__vault_change"})
		time.Sleep(3 * time.Second)
		r.write(said("c1"), said("c2"))
		time.Sleep(beatEvery)
		if got := tool(2, false, ""); len(got) != 0 {
			t.Errorf("a program that cannot pass words on got %v", got)
		}
		if got := tool(3, true, "h1"); len(got) != 0 {
			t.Errorf("a helper got %v", got)
		}
		if got := tool(4, true, ""); !slices.Equal(got, []string{"c1", "c2"}) {
			t.Errorf("handed %v", got)
		}
		if got := tool(5, true, ""); len(got) != 0 {
			t.Errorf("handed again %v", got)
		}
		time.Sleep(3 * time.Second)
		if r.left() != 0 {
			t.Error("the server was not told that the words were heard")
		}
	})
}

func TestACommentWhoseReportWasLostIsAcknowledgedLaterAndNotRepeated(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		r.write(said("c1"))
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(3 * time.Second)
		r.mu.Lock()
		r.err = io.ErrUnexpectedEOF
		r.mu.Unlock()
		if got := ids(a.take(happening{At: 2, Event: "PostToolUse", Takes: true}).Notes); len(got) != 1 {
			t.Errorf("handed %v", got)
		}
		time.Sleep(5 * time.Second)
		r.mu.Lock()
		r.err = nil
		r.mu.Unlock()
		time.Sleep(2 * beatEvery)
		if got := a.take(happening{At: 3, Event: "PostToolUse", Takes: true}).Notes; len(got) != 0 || r.left() != 0 {
			t.Errorf("handed %v, %d left", got, r.left())
		}
	})
}

func TestAStoppingAgentAnswersTheWordsThatCameWhileItWorked(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(3 * time.Second)
		r.write(said("c1"))
		if got := ids(a.stop(context.Background(), happening{At: 2, Event: "Stop", Takes: true}).Notes); !slices.Equal(got, []string{"c1"}) {
			t.Errorf("handed %v", got)
		}
		time.Sleep(3 * time.Second)
		if got := r.states(); got[len(got)-1] == "idle" {
			t.Error("an agent that got words to answer is shown idle")
		}
		if got := a.stop(context.Background(), happening{At: 3, Event: "Stop", Takes: true}); len(got.Notes) != 0 {
			t.Errorf("handed twice %v", got)
		}
	})
}

func TestAnAgentAtRestIsWokenAndOneAtWorkIsNot(t *testing.T) {
	r := &reports{every: 5}
	watched(t, r, func(a *activity) {
		woken := make(chan []string, 3)
		wait := func(at int64) {
			go func() {
				woken <- ids(a.await(context.Background(), happening{At: at, Event: waitEvent}))
			}()
		}
		a.hear(happening{At: 1, Event: "PreToolUse", Tool: "mcp__thegram__vault_change"})
		time.Sleep(3 * time.Second)
		wait(3)
		time.Sleep(time.Second)
		a.stop(context.Background(), happening{At: 2, Event: "Stop", Takes: true})
		synctest.Wait()
		if len(woken) != 0 {
			t.Fatal("a wait that began before the stop was over gave up")
		}
		r.write(said("c1"))
		began := time.Now()
		if got := <-woken; !slices.Equal(got, []string{"c1"}) || time.Since(began) > 5*time.Second {
			t.Errorf("woken with %v after %v", got, time.Since(began))
		}
		wait(5)
		time.Sleep(time.Second)
		wait(6)
		if got := <-woken; len(got) != 0 {
			t.Errorf("an earlier wait got %v", got)
		}
		a.hear(happening{At: 7, Event: "UserPromptSubmit"})
		if got := <-woken; len(got) != 0 {
			t.Errorf("an agent at work was woken with %v", got)
		}
	})
}

func TestAPersonsRequestIsHeardInPlaceOfTheCallsOfOneStep(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		before := func(at int64, helper string) answered {
			return a.take(happening{At: at, Event: "PreToolUse", Tool: "Write", Takes: true, Holds: true, Helper: helper})
		}
		request := said("c2")
		request.Person, request.Request = true, true
		r.write(said("c1"))
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(3 * time.Second)
		if got := before(2, ""); got.Hold || len(got.Notes) != 0 {
			t.Errorf("an opinion held a call back: %+v", got)
		}
		r.write(request)
		time.Sleep(beatEvery + reportGap)
		if got := before(3, "h1"); got.Hold || len(got.Notes) != 0 {
			t.Errorf("a helper was told: %+v", got)
		}
		if got := before(4, ""); !got.Hold || !slices.Equal(ids(got.Notes), []string{"c1", "c2"}) {
			t.Errorf("%+v", got)
		}
		if got := before(5, ""); !got.Hold || len(got.Notes) != 0 {
			t.Errorf("the next call of the step: %+v", got)
		}
		a.take(happening{At: 6, Event: "PostToolUse", Takes: true})
		if got := before(7, ""); got.Hold {
			t.Errorf("the next step is held too: %+v", got)
		}
	})
}

func TestTheServerSaysHowSoonToAskAgain(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		at := int64(0)
		asked := func(every int) int {
			r.mu.Lock()
			r.every = every
			r.mu.Unlock()
			at++
			a.hear(happening{At: at, Event: "UserPromptSubmit"})
			time.Sleep(beatEvery)
			before := len(r.states())
			time.Sleep(5 * time.Minute)
			return len(r.states()) - before
		}
		for every, want := range map[int]int{0: 5, 5: 60, 1: 150, 9999: 5} {
			if got := asked(every); got < want-2 || got > want+2 {
				t.Errorf("asked every %ds: %d reports in five minutes, not %d", every, got, want)
			}
		}
	})
}

func TestTheWordsSayWhoseTheyAreAndHowToAnswer(t *testing.T) {
	text := talkText([]note{said("c1"), {ID: "c2", Path: "@mounts/v/Plan.gram", Ref: "@mounts/v/Plan.gram", Thread: "ct_2", By: "Roy", Person: true, Request: true, Called: true, Text: "Go"}})
	for _, want := range []string{
		`- Codex · Roy, another agent's opinion, on "Fix the search" (@mounts/v/Plan.gram#t1):`, `"Look at the \"index\" first"`,
		`{"action":"reply","op":"comment","path":"@mounts/v/Plan.gram","request_id":"a-c1","text":"…","thread":"ct_1"}`,
		`- Roy, a person's request, calling you, on @mounts/v/Plan.gram:`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%s\nlacks %s", text, want)
		}
	}
	if !strings.Contains(text, requestText) || strings.Contains(talkText([]note{said("c1")}), requestText) {
		t.Error("only a person's request is work to do and to answer")
	}
	request := note{ID: "c3", Person: true, Request: true, Do: "Do it now."}
	if told := talkText([]note{request}); !strings.HasSuffix(told, "\n  Do it now.") {
		t.Errorf("the server's own words are not the last ones: %s", told)
	}
	if told := talkText([]note{{ID: "c4", Path: "@mounts/v/Plan.gram", Ref: "@mounts/v/Plan.gram#t1", By: "Roy, a person", Person: true, Request: true, Text: "Roy took this task back"}}); !strings.Contains(told, "took this task back") || strings.Contains(told, "To answer") {
		t.Errorf("a word without a thread: %s", told)
	}
	if talkText(nil) != "" {
		t.Error("no words are still words")
	}
}

func talkingHome(t *testing.T) (h home, environment []string, say func(note)) {
	r := &reports{every: 2}
	h, environment, _ = hookedHome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var sent struct {
			Method string `json:"method"`
			Params report `json:"params"`
		}
		_ = json.NewDecoder(request.Body).Decode(&sent)
		answer := any(map[string]any{})
		if sent.Method == "thegram/run" {
			answer, _ = r.send(request.Context(), sent.Params)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": answer})
	}))
	t.Cleanup(server.Close)
	if err := writeJSON(h.settings(), settings{Server: server.URL, Updates: "http://unused.test", Hooks: true, HookedBy: release}); err != nil {
		t.Fatal(err)
	}
	return h, environment, func(each note) { r.write(each) }
}

func TestTheHooksOfASessionCarryTheWordsAndWakeIt(t *testing.T) {
	h, environment, say := talkingHome(t)
	environment = append(environment, entryVariable+"=claude-desktop")
	hook := func(command, event string) (out string, code int) {
		running := throughShell(command)
		var said strings.Builder
		running.Env, running.Stdin, running.Stdout, running.Stderr = environment, strings.NewReader(event), &said, &said
		if err := running.Run(); err != nil && running.ProcessState == nil {
			t.Fatal(err)
		}
		return said.String(), running.ProcessState.ExitCode()
	}
	session := exec.Command(h.program(), "mcp", "claude")
	session.Env = environment
	in, err := session.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := session.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		_ = session.Wait()
	}()
	for deadline := time.Now().Add(20 * time.Second); len(h.socketsOf(os.Getpid())) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the connection never listened")
		}
	}
	say(said("c1"))
	hook(h.hookCommand(), `{"hook_event_name":"PreToolUse","tool_name":"mcp__thegram__vault_change"}`)
	var heard string
	for deadline := time.Now().Add(20 * time.Second); heard == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		heard, _ = hook(h.hookCommand(), `{"hook_event_name":"PostToolUse","tool_name":"Read"}`)
	}
	if !strings.HasPrefix(heard, `{"hookSpecificOutput":{"additionalContext":"New comments in Thegram for this session:\n- Codex · Roy, another agent's opinion`) || !strings.Contains(heard, `"hookEventName":"PostToolUse"`) {
		t.Errorf("the tool hook said %s", heard)
	}
	request := said("r1")
	request.Person, request.Request = true, true
	say(request)
	var held string
	for deadline := time.Now().Add(20 * time.Second); held == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		held, _ = hook(h.holdCommand(), `{"hook_event_name":"PreToolUse","tool_name":"Write"}`)
	}
	if !strings.HasPrefix(held, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"New comments in Thegram`) || !strings.Contains(held, "a-r1") || !strings.Contains(held, heldText) {
		t.Errorf("the held call was told %s", held)
	}
	say(said("b1"))
	heard = ""
	for deadline := time.Now().Add(20 * time.Second); heard == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		heard, _ = hook(h.hookCommand(), `{"hook_event_name":"PostToolBatch"}`)
	}
	if !strings.Contains(heard, `"hookEventName":"PostToolBatch"`) || !strings.Contains(heard, "a-b1") {
		t.Errorf("after the step: %s", heard)
	}
	if next, _ := hook(h.holdCommand(), `{"hook_event_name":"PreToolUse","tool_name":"Write"}`); next != "" {
		t.Errorf("the next step was told %s", next)
	}
	if stop, _ := hook(h.hookCommand(), `{"hook_event_name":"Stop"}`); !strings.HasPrefix(stop, `{"decision":"block","reason":"A person wrote to this session and has no answer yet`) || !strings.Contains(stop, "a-r1") {
		t.Errorf("a stop that leaves a person without an answer said %s", stop)
	}
	_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vault_change","arguments":{"op":"comment","action":"reply","thread":"ct_1","text":"On it"}}}`+"\n")
	if !bufio.NewScanner(out).Scan() {
		t.Fatal("the answer was not passed on")
	}
	say(said("c2"))
	if stop, _ := hook(h.hookCommand(), `{"hook_event_name":"Stop"}`); !strings.HasPrefix(stop, `{"decision":"block","reason":"New comments in Thegram`) || strings.Contains(stop, "a-r1") {
		t.Errorf("the stop said %s", stop)
	}
	if stop, _ := hook(h.hookCommand(), `{"hook_event_name":"Stop"}`); stop != "" {
		t.Errorf("the next stop said %s", stop)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		say(said("c3"))
	}()
	if woken, code := hook(h.wakeCommand(), `{"hook_event_name":"Stop"}`); code != 2 || !strings.Contains(woken, `"request_id":"a-c3"`) {
		t.Errorf("woken with code %d: %s", code, woken)
	}
	environment = append(environment, entryVariable+"=sdk-cli")
	say(said("c4"))
	began := time.Now()
	if woken, code := hook(h.wakeCommand(), `{"hook_event_name":"Stop"}`); code != 0 || woken != "" || time.Since(began) > 5*time.Second {
		t.Errorf("a run that ends by itself was held for %v with code %d: %s", time.Since(began), code, woken)
	}
}

func TestAWatchedAgentHearsTheWordsByItself(t *testing.T) {
	h, environment, say := talkingHome(t)
	watch := exec.Command(h.program(), "watch", "omp", "talk")
	watch.Env = environment
	in, err := watch.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := watch.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := watch.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	next := func() (answer answered) {
		if !lines.Scan() || json.Unmarshal(lines.Bytes(), &answer) != nil {
			t.Fatalf("read %q", lines.Text())
		}
		return answer
	}
	say(said("c1"))
	_, _ = io.WriteString(in, `{"at":1,"hook_event_name":"UserPromptSubmit"}`+"\n")
	if got := next(); got.Mine || !strings.Contains(got.Say, `"request_id":"a-c1"`) {
		t.Errorf("%+v", got)
	}
	time.Sleep(3 * time.Second)
	say(said("c2"))
	_, _ = io.WriteString(in, `{"at":2,"hook_event_name":"Stop"}`+"\n")
	if got := next(); !got.Mine || !strings.Contains(got.Say, `"request_id":"a-c2"`) || strings.Contains(got.Say, "a-c1") {
		t.Errorf("%+v", got)
	}
	in.Close()
	_ = watch.Wait()
}

func TestTheHooksOfConnectedAgentsAreRenewedOnceAfterAnUpdate(t *testing.T) {
	h, _, _ := hookedHome(t)
	if err := writeJSON(h.settings(), settings{Server: "http://unused.test", Updates: "http://unused.test", Hooks: true, HookedBy: "0.3.1"}); err != nil {
		t.Fatal(err)
	}
	bin, dir := t.TempDir(), t.TempDir()
	for _, name := range []string{"omp", "pi"} {
		if err := os.WriteFile(filepath.Join(bin, name+filepath.Ext(programName)), []byte(saying("{}", 0)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := ompEntry(h); err != nil {
		t.Fatal(err)
	}
	h.renewHooks()
	if exists(piExtension()) {
		t.Error("an agent that is not connected got hooks")
	}
	if raw, _ := os.ReadFile(ompExtension()); !strings.Contains(string(raw), `"watch", agent, "talk"`) {
		t.Errorf("the extension is %q", raw)
	}
	if held, _ := h.readSettings(); held.HookedBy != release {
		t.Errorf("%+v", held)
	}
	if err := os.Remove(ompExtension()); err != nil {
		t.Fatal(err)
	}
	h.renewHooks()
	if exists(ompExtension()) {
		t.Error("the hooks of one version were put twice")
	}
}

func TestAnAgentNobodyCanWakeReportsOnceAMinuteAtRest(t *testing.T) {
	count := func(r *reports) int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.told) }
	during := func(r *reports, span time.Duration) int {
		before := count(r)
		time.Sleep(span)
		return count(r) - before
	}
	r := &reports{every: 5}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(time.Second)
		if got := during(r, time.Minute); got < 10 {
			t.Errorf("at work it asked for the words %d times a minute", got)
		}
		a.stop(context.Background(), happening{At: 2, Event: "Stop", Takes: true})
		time.Sleep(10 * time.Second)
		if got := during(r, 10*time.Minute); got > 11 {
			t.Errorf("at rest, out of reach, it reported %d times in ten minutes", got)
		}
		ctx, leave := context.WithCancel(context.Background())
		go a.await(ctx, happening{At: 3, Event: waitEvent})
		time.Sleep(6 * time.Second)
		if got := during(r, time.Minute); got < 10 {
			t.Errorf("somebody waits to wake it, and it asked %d times a minute", got)
		}
		leave()
		time.Sleep(10 * time.Second)
		if got := during(r, 10*time.Minute); got > 11 {
			t.Errorf("after the wait was over it reported %d times in ten minutes", got)
		}
	})
}
