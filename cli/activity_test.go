package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type reports struct {
	mu    sync.Mutex
	told  []report
	held  []heldTask
	mail  []note
	every int
	err   error
}

func (r *reports) send(_ context.Context, told report) (answered, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.told = append(r.told, told)
	r.mail = slices.DeleteFunc(r.mail, func(each note) bool { return slices.Contains(told.Heard, each.ID) })
	return answered{Held: slices.Clone(r.held), Notes: slices.Clone(r.mail), Every: r.every}, r.err
}

func (r *reports) states() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	states := make([]string, len(r.told))
	for at, each := range r.told {
		states[at] = strings.TrimSuffix(each.State+" "+each.What, " ")
	}
	return states
}

func watched(t *testing.T, r *reports, check func(a *activity)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		a := newActivity(r.send)
		go a.run(ctx)
		check(a)
		cancel()
		synctest.Wait()
	})
}

func TestTheScreenFollowsWhatTheAgentDoes(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		for at, each := range []happening{
			{Event: "SessionStart", Source: "startup", Place: "/work/shop"},
			{Event: "UserPromptSubmit"},
			{Event: "PreToolUse", Tool: "Bash"},
			{Event: "PermissionRequest", Tool: "Bash"},
			{Event: "PostToolUse", Tool: "Bash"},
			{Event: "SessionStart", Source: "compact"},
			{Event: "PreToolUse", Tool: "mcp__thegram__vault_query"},
			{Event: "PreToolUse", Tool: "AskUserQuestion"},
			{Event: "Interrupt"},
		} {
			each.At = int64(at + 1)
			a.hear(each)
			time.Sleep(3 * time.Second)
		}
		a.hear(happening{At: 4, Event: "PreToolUse", Tool: "Edit"})
		time.Sleep(3 * time.Second)
	})
	want := []string{"idle", "working thinking", "working command", "waiting approval", "working thinking", "working thegram", "waiting question", "idle"}
	if got := slices.Compact(r.states()); !slices.Equal(got, want) {
		t.Errorf("told %q\nwant %q", got, want)
	}
	for _, each := range r.told {
		if each.Place != "shop" {
			t.Errorf("place %q", each.Place)
		}
	}
}

func TestABusyAgentIsNotSentOneReportPerTool(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		for at := range 100 {
			a.hear(happening{At: int64(at + 1), Event: "PreToolUse", Tool: []string{"Bash", "Read"}[at%2]})
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(3 * time.Second)
	})
	if got := r.states(); len(got) > 5 || got[len(got)-1] != "working read" {
		t.Errorf("told %q", got)
	}
}

func TestOneOfSeveralSessionsStoppingLeavesTheAgentAtWork(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Session: "a", Event: "PreToolUse", Tool: "Bash"})
		a.hear(happening{At: 2, Session: "b", Event: "PreToolUse", Tool: "Read"})
		time.Sleep(3 * time.Second)
		a.hear(happening{At: 3, Session: "b", Event: "Interrupt"})
		time.Sleep(3 * time.Second)
		a.hear(happening{At: 4, Session: "a", Event: "Interrupt"})
		time.Sleep(3 * time.Second)
	})
	if got := r.states(); got[len(got)-1] != "idle" || got[len(got)-2] != "working command" {
		t.Errorf("told %q", got)
	}
}

func TestHelpersAreShownUntilTheyEnd(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "SubagentStart", Helper: "h1", Kind: "explorer"})
		a.hear(happening{At: 2, Event: "SubagentStart", Helper: "h1", Kind: "explorer"})
		a.hear(happening{At: 3, Event: "PreToolUse", Tool: "Grep", Helper: "h1"})
		a.hear(happening{At: 4, Event: "PreToolUse", Tool: "Grep", Helper: "unknown"})
		time.Sleep(3 * time.Second)
		a.hear(happening{At: 5, Event: "SubagentStop", Helper: "h1"})
		time.Sleep(3 * time.Second)
	})
	last := r.told[len(r.told)-1]
	if before := r.told[len(r.told)-2]; !slices.Equal(before.Helpers, []helper{{"h1", "explorer", working, "read"}}) {
		t.Errorf("helpers %+v", before.Helpers)
	}
	if len(last.Helpers) != 0 {
		t.Errorf("an ended helper is still shown: %+v", last.Helpers)
	}
}

func TestAnAgentThatWentSilentStopsLookingBusy(t *testing.T) {
	r := &reports{}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(thinkLimit + 2*beatEvery)
	})
	if got := r.states(); got[len(got)-1] != "idle" {
		t.Errorf("told %q", got)
	}
}

func TestAStoppingAgentHearsOfATaskItLeftOpenOnlyOnce(t *testing.T) {
	r := &reports{held: []heldTask{{"work/shop.gram#t-1", "Fix the cart"}}}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		time.Sleep(3 * time.Second)
		if held := a.stop(context.Background(), happening{At: 2, Event: "Stop"}).Held; len(held) != 1 {
			t.Errorf("held %v", held)
		}
		time.Sleep(3 * time.Second)
		if got := r.states(); got[len(got)-1] == "idle" {
			t.Error("an agent that was told to go on is shown idle")
		}
		if held := a.stop(context.Background(), happening{At: 3, Event: "Stop"}).Held; len(held) != 0 {
			t.Errorf("told twice: %v", held)
		}
		time.Sleep(3 * time.Second)
		if got := r.states(); got[len(got)-1] != "idle" {
			t.Errorf("told %q", got)
		}
		time.Sleep(remindGap)
		if held := a.stop(context.Background(), happening{At: 4, Event: "Stop"}).Held; len(held) != 1 {
			t.Error("a task still held much later is not mentioned again")
		}
	})
}

func TestAnAgentWhoseHelpersAreAtWorkIsNotAskedToCloseItsTask(t *testing.T) {
	r := &reports{held: []heldTask{{"work/shop.gram#t-1", "Fix the cart"}}}
	watched(t, r, func(a *activity) {
		a.hear(happening{At: 1, Event: "UserPromptSubmit"})
		a.hear(happening{At: 2, Event: "SubagentStart", Helper: "h1"})
		if held := a.stop(context.Background(), happening{At: 3, Event: "Stop"}).Held; len(held) != 0 {
			t.Errorf("held %v", held)
		}
		a.hear(happening{At: 4, Event: "SubagentStop", Helper: "h1"})
		if held := a.stop(context.Background(), happening{At: 5, Event: "Stop"}).Held; len(held) != 1 {
			t.Errorf("held %v", held)
		}
		request := said("c1")
		request.Person, request.Request = true, true
		r.write(request)
		time.Sleep(beatEvery + reportGap)
		if got := ids(a.take(happening{At: 6, Event: "PostToolUse", Takes: true}).Notes); len(got) != 1 {
			t.Fatalf("handed %v", got)
		}
		a.did(deed{Answers: request.Thread}, true)
		time.Sleep(time.Second)
		a.did(deed{Writes: true}, true)
		a.hear(happening{At: 7, Event: "SubagentStart", Helper: "h2"})
		if owed := a.stop(context.Background(), happening{At: 8, Event: "Stop", Takes: true}).Owed; owed != "" {
			t.Errorf("asked for the outcome before the helper is through: %s", owed)
		}
		a.hear(happening{At: 9, Event: "SubagentStop", Helper: "h2"})
		if owed := a.stop(context.Background(), happening{At: 10, Event: "Stop", Takes: true}).Owed; !strings.Contains(owed, `"done-c1"`) {
			t.Errorf("not asked for the outcome: %q", owed)
		}
	})
}

func TestAServerThatTakesNoReportsIsLeftAlone(t *testing.T) {
	r := &reports{err: refusedReport{codeNoMethod}}
	watched(t, r, func(a *activity) {
		for at := range 10 {
			a.hear(happening{At: int64(at + 1), Event: []string{"UserPromptSubmit", "Interrupt"}[at%2]})
			time.Sleep(time.Minute)
		}
	})
	if got := r.states(); len(got) != 1 {
		t.Errorf("told %d times", len(got))
	}
}

type toldCall struct{ method, session, params string }

func hookedHome(t *testing.T) (h home, environment []string, told chan toldCall) {
	told = make(chan toldCall, 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		told <- toldCall{r.Method + " " + sent.Method, r.Header.Get("Mcp-Session-Id"), string(sent.Params)}
		if sent.Method == "thegram/run" {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"held":[{"ref":"work/shop.gram#t-1","title":"Fix the <cart>"}]}}`)
		} else {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		}
	}))
	t.Cleanup(server.Close)
	short, err := os.MkdirTemp(shortTemp, "tg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	h = installHere(t, server.URL)
	if err := os.Rename(h.dir, filepath.Join(short, "h")); err != nil {
		t.Fatal(err)
	}
	h = home{filepath.Join(short, "h")}
	if err := writeJSON(h.settings(), settings{Server: server.URL, Updates: "http://unused.test", Hooks: true, HookedBy: release}); err != nil {
		t.Fatal(err)
	}
	environment = append(slices.DeleteFunc(os.Environ(), func(each string) bool { return strings.HasPrefix(each, "THEGRAM_") }), "THEGRAM_TEST_PROGRAM=1")
	return h, append(environment, livingIn(short)...), told
}

func TestAWatchedAgentIsOneSessionFromItsStartToItsEnd(t *testing.T) {
	h, environment, told := hookedHome(t)
	watch := exec.Command(h.program(), "watch", "omp")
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
	_, _ = io.WriteString(in, `{"at":1,"hook_event_name":"UserPromptSubmit","cwd":"/work/shop"}`+"\n")
	first := <-told
	if first.method != "POST thegram/run" || !strings.HasPrefix(first.session, "omp.") || first.params != `{"state":"working","what":"thinking","place":"shop"}` {
		t.Fatalf("%+v", first)
	}
	tool := exec.Command(h.program(), "mcp", "omp")
	tool.Env = append(slices.Clone(environment), processVariable+"="+strconv.Itoa(os.Getpid()))
	tool.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	if err := tool.Run(); err != nil {
		t.Fatal(err)
	}
	if got := <-told; got.method != "POST tools/list" || got.session != first.session {
		t.Errorf("a call of the same window: %+v", got)
	}
	_, _ = io.WriteString(in, `{"at":2,"hook_event_name":"Stop"}`+"\n")
	line := make([]byte, 2000)
	n, _ := out.Read(line)
	if got := string(line[:n]); got != `{"mine":true,"held":[{"ref":"work/shop.gram#t-1","title":"Fix the \u003ccart\u003e"}],"say":`+string(quoted(reminder([]heldTask{{"work/shop.gram#t-1", "Fix the <cart>"}})))+"}\n" {
		t.Errorf("the stop was answered %s", got)
	}
	in.Close()
	if err := watch.Wait(); err != nil {
		t.Error(err)
	}
	var last toldCall
	for len(told) > 0 {
		if last.method == "DELETE " {
			t.Error("told after the end")
		}
		last = <-told
	}
	if last.method != "DELETE " || last.session != first.session {
		t.Errorf("the session ended with %+v", last)
	}
}

func TestAConversationOpenedAgainGoesByTheSameName(t *testing.T) {
	named := func(heard ...happening) string {
		window := newActivity((&reports{}).send)
		for at, each := range heard {
			each.At = int64(at + 1)
			window.take(each)
		}
		told, _ := window.current()
		return told.Conversation
	}
	talk := happening{Event: "UserPromptSubmit", Session: "0198-talk", Place: "/work/shop"}
	first, again := named(talk), named(happening{Event: "SessionStart", Source: "resume", Session: talk.Session, Place: talk.Place})
	if len(first) != 32 || strings.Contains(first, "0198") || again != first {
		t.Errorf("%q, and opened again %q", first, again)
	}
	if other := named(talk, happening{Event: "UserPromptSubmit", Session: "0199-new", Place: talk.Place}); other == first || other == "" {
		t.Errorf("a new conversation in the same window goes by %q", other)
	}
	if none := named(happening{Event: "UserPromptSubmit", Place: talk.Place}); none != "" {
		t.Errorf("one its agent has no name for goes by %q", none)
	}
}

func TestEachConversationOfOneAppIsItsOwnSession(t *testing.T) {
	apart := []*listening{}
	for _, place := range []string{"/work/shop", "/work/shop", "/work/site"} {
		apart = append(apart, &listening{activity: newActivity((&reports{}).send), agent: "codex", place: place})
	}
	for _, each := range apart {
		each.settled = func(session string) {
			for _, other := range apart {
				if other != each {
					other.release(session)
				}
			}
		}
	}
	takes := func(session, place string) int {
		for round := range rounds {
			for at, each := range apart {
				if each.mine(happening{Session: session, Event: "UserPromptSubmit", Place: place, Round: round}) {
					return at
				}
			}
		}
		return -1
	}
	if takes("site", "/work/site") != 2 || takes("a", "/work/shop") != 0 || takes("b", "/work/shop") != 1 || takes("a", "/work/shop") != 0 {
		t.Error("a conversation is not kept to the connection of its folder")
	}
	if takes("d", "/work/shop") != -1 {
		t.Error("a conversation without a connection was given another's")
	}
	apart[0].serve("b")
	for deadline := time.Now().Add(5 * time.Second); takes("a", "/work/shop") != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the connection that was guessed wrong stayed wrong")
		}
	}
	if takes("b", "/work/shop") != 0 {
		t.Error("a settled conversation moved")
	}
	if folder := (&listening{agent: "opencode", place: "/work/shop"}); !folder.mine(happening{Place: "/work/shop"}) || folder.mine(happening{Place: "/work/other"}) {
		t.Error("a project took another project's session")
	}
}

func TestAHookReachesTheConnectionOfItsAgent(t *testing.T) {
	h, environment, told := hookedHome(t)
	hook := func(event string) string {
		command := throughShell(h.hookCommand())
		command.Env, command.Stdin = environment, strings.NewReader(event)
		out, err := command.Output()
		if err != nil {
			t.Fatalf("%s: %v", event, err)
		}
		return string(out)
	}
	start := `{"hook_event_name":"SessionStart","source":"startup","cwd":"/work/shop"}`
	if said := hook(start); !strings.Contains(said, `"additionalContext":"Thegram is connected`) {
		t.Errorf("without a connection the start says %q", said)
	}
	session := exec.Command(h.program(), "mcp", "claude")
	session.Env = environment
	in, err := session.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); len(h.socketsOf(os.Getpid())) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the connection never listened")
		}
	}
	secret := `{"hook_event_name":"PreToolUse","tool_name":"Bash","cwd":"/work/shop","tool_input":{"command":"echo SECRET"},"prompt":"SECRET"}`
	if said := hook(secret); said != "" {
		t.Errorf("a tool hook said %q", said)
	}
	if got := <-told; !strings.HasPrefix(got.session, "claude.") || got.params != `{"state":"working","what":"command","place":"shop","hears":true,"reminds":true}` {
		t.Errorf("told %+v", got)
	}
	if said := hook(`{"hook_event_name":"Stop","stop_hook_active":false}`); !strings.Contains(said, `{"decision":"block","reason":"This session still holds work in Thegram:\n- Fix the <cart> (work/shop.gram#t-1)\n`) {
		t.Errorf("the stop said %q", said)
	}
	if said := hook(`{"hook_event_name":"Stop","stop_hook_active":true}`); said != "" {
		t.Errorf("the second stop said %q", said)
	}
	in.Close()
	if err := session.Wait(); err != nil {
		t.Error(err)
	}
	if left := h.socketsOf(os.Getpid()); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
