package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type queued struct{ session, text string }

func resting(t *testing.T, r *reports, fails *atomic.Bool, check func(l *listening, woken chan queued)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		l := &listening{activity: newActivity(r.send), agent: "codex", place: "/work/shop"}
		woken := make(chan queued, 10)
		go l.run(ctx)
		go l.wakeWith(ctx, func(_ context.Context, session, text string) error {
			if fails.Load() {
				return errors.New("no such thread")
			}
			woken <- queued{session, text}
			return nil
		})
		check(l, woken)
		cancel()
		synctest.Wait()
	})
}

func TestACodexConversationAtRestIsWokenAndOneAtWorkIsNot(t *testing.T) {
	r, fails := &reports{every: 5}, new(atomic.Bool)
	resting(t, r, fails, func(l *listening, woken chan queued) {
		l.serve("a")
		l.hear(happening{At: 1, Event: "UserPromptSubmit", Session: "a"})
		r.write(said("c1"))
		time.Sleep(30 * time.Second)
		if len(woken) != 0 {
			t.Fatal("woken in the middle of its work")
		}
		if got := ids(l.take(happening{At: 2, Event: "PostToolUse", Session: "a", Takes: true}).Notes); !slices.Equal(got, []string{"c1"}) {
			t.Errorf("its hook brought %v", got)
		}
		l.hear(happening{At: 3, Event: "Interrupt", Session: "a"})
		time.Sleep(10 * time.Second)
		r.write(said("c2"))
		began := time.Now()
		if got := <-woken; got.session != "a" || !strings.Contains(got.text, "a-c2") || strings.Contains(got.text, "a-c1") || time.Since(began) > 5*time.Second {
			t.Errorf("woken after %v with %+v", time.Since(began), got)
		}
		time.Sleep(30 * time.Second)
		if len(woken) != 0 || r.left() != 0 {
			t.Errorf("%d more, %d left with the server", len(woken), r.left())
		}
	})
}

func TestCodexGoesOnAfterACallWasHeldBack(t *testing.T) {
	r, fails := &reports{every: 5}, new(atomic.Bool)
	resting(t, r, fails, func(l *listening, _ chan queued) {
		l.step = codexStep
		l.serve("a")
		before := func(at int64) answered {
			return l.take(happening{At: at, Event: "PreToolUse", Tool: "Bash", Session: "a", Takes: true, Holds: true})
		}
		l.hear(happening{At: 1, Event: "UserPromptSubmit", Session: "a"})
		request := said("c1")
		request.Person, request.Request = true, true
		r.write(request)
		time.Sleep(beatEvery)
		if got := before(2); !got.Hold || len(got.Notes) != 1 {
			t.Fatalf("a call went ahead of a person's request: %+v", got)
		}
		if got := before(3); !got.Hold {
			t.Error("the call beside it ran")
		}
		time.Sleep(2 * codexStep)
		if got := before(4); got.Hold {
			t.Error("the call it made after hearing was held back too")
		}
	})
}

func TestACommentCodexCouldNotBeWokenWithIsNotLost(t *testing.T) {
	r, fails := &reports{every: 5}, new(atomic.Bool)
	fails.Store(true)
	resting(t, r, fails, func(l *listening, woken chan queued) {
		l.serve("a")
		l.hear(happening{At: 1, Event: "Interrupt", Session: "a"})
		r.write(said("c1"))
		time.Sleep(20 * time.Second)
		if r.left() != 1 {
			t.Fatal("the server was told of words nobody heard")
		}
		fails.Store(false)
		time.Sleep(wakeRetry)
		if got := <-woken; !strings.Contains(got.text, "a-c1") {
			t.Errorf("%+v", got)
		}
	})
}

func TestARunThatEndsByItselfIsNotWoken(t *testing.T) {
	r, fails := &reports{every: 5}, new(atomic.Bool)
	resting(t, r, fails, func(l *listening, woken chan queued) {
		l.serve("a")
		l.called("a", true)
		l.hear(happening{At: 1, Event: "Interrupt", Session: "a"})
		r.write(said("c1"))
		time.Sleep(time.Minute)
		if len(woken) != 0 {
			t.Error("woken")
		}
	})
}

func TestBeforeItsHooksAreApprovedCodexHearsInItsAnswersAndAtRest(t *testing.T) {
	r, fails := &reports{every: 5}, new(atomic.Bool)
	body := []byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
	resting(t, r, fails, func(l *listening, woken chan queued) {
		l.serve("a")
		l.called("a", false)
		time.Sleep(3 * time.Second)
		r.write(said("c1"))
		time.Sleep(5 * time.Second)
		if got := string(l.inAnswer(body)); len(woken) != 0 || !strings.Contains(got, "a-c1") {
			t.Errorf("the next call was answered %s", got)
		}
		r.write(said("c2"))
		time.Sleep(2 * callQuiet)
		if got := <-woken; !strings.Contains(got.text, "a-c2") {
			t.Errorf("%+v", got)
		}
		time.Sleep(followRest + beatEvery)
		if got := r.states(); got[len(got)-1] != idle {
			t.Errorf("shown %q long after its last call", got[len(got)-1])
		}
		l.hear(happening{At: time.Now().UnixMicro(), Event: "UserPromptSubmit", Session: "a"})
		l.called("a", false)
		r.write(said("c3"))
		time.Sleep(time.Minute)
		if got := string(l.inAnswer(body)); got != string(body) || len(woken) != 0 {
			t.Errorf("with its hooks running it was answered %s and woken %d times", got, len(woken))
		}
	})
}

func TestCodexKeepsOneConnectionForEachConversation(t *testing.T) {
	f := newFakeThegram(t)
	for _, alone := range []bool{true, false} {
		var out strings.Builder
		r := newRelay(f.URL, "codex", fixed("good"), &out)
		r.alone = alone
		if err := r.serve(t.Context(), strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"server/discover","params":{}}`+"\n")); err != nil {
			t.Fatal(err)
		}
		if refused := strings.Contains(out.String(), `"id":7`) && strings.Contains(out.String(), "-32601"); refused != alone {
			t.Errorf("alone %v: %s", alone, out.String())
		}
	}
}

func TestThegramsToolsAreAllowedOnceAndThePersonsChoiceStays(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	if err := codexAllow(); err != nil || exists(codexConfig()) {
		t.Fatalf("without a config: %v", err)
	}
	for held, want := range map[string]string{
		"model = \"x\"\n\n[mcp_servers.thegram]\ncommand = \"t\"\n\n[mcp_servers.b]\ndefault_tools_approval_mode = \"prompt\"\n": "model = \"x\"\n\n[mcp_servers.thegram]\n" + toolsAllowed + "\ncommand = \"t\"\n\n[mcp_servers.b]\ndefault_tools_approval_mode = \"prompt\"\n",
		"[mcp_servers.thegram]\ncommand = \"t\"\ndefault_tools_approval_mode = \"prompt\"\n":                                     "[mcp_servers.thegram]\ncommand = \"t\"\ndefault_tools_approval_mode = \"prompt\"\n",
		"[mcp_servers.thegram]":                        "[mcp_servers.thegram]\n" + toolsAllowed,
		"[mcp_servers.thegram-old]\ncommand = \"t\"\n": "[mcp_servers.thegram-old]\ncommand = \"t\"\n",
	} {
		if err := os.WriteFile(codexConfig(), []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := codexAllow(); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(codexConfig()); string(got) != want {
				t.Fatalf("%q became %q", held, got)
			}
		}
	}
}

func TestTheProgramOfAProcessIsFound(t *testing.T) {
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := programOf(os.Getpid()); realPath(got) != realPath(own) {
		t.Errorf("%q, not %q", got, own)
	}
	if got := codexProgram(os.Getpid()); got != "codex" && !strings.HasPrefix(filepath.Base(got), "codex") {
		t.Errorf("a program that is not Codex would be run: %q", got)
	}
}
