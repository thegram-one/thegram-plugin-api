package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func TestCodexIsRemindedOfAPersonItHasNotAnswered(t *testing.T) {
	unanswered := func(text string) bool { return strings.Contains(text, "has no answer yet") }
	tool := func(l *listening) (held bool, text string) {
		said := l.take(happening{At: time.Now().UnixMicro(), Event: "PreToolUse", Tool: "Bash", Session: "a", Takes: true, Holds: true})
		if said.Hold {
			return true, stopText(said)
		}
		time.Sleep(time.Second)
		return false, stopText(l.take(happening{At: time.Now().UnixMicro(), Event: "PostToolUse", Session: "a", Takes: true}))
	}
	stops := func(l *listening) string {
		return stopText(l.take(happening{At: time.Now().UnixMicro(), Event: "Stop", Session: "a", Takes: true}))
	}
	t.Run("whose words held a call back", func(t *testing.T) {
		r := &reports{every: 5}
		resting(t, r, new(atomic.Bool), func(l *listening, _ chan queued) {
			l.step = codexStep
			l.serve("a")
			l.hear(happening{At: time.Now().UnixMicro(), Event: "UserPromptSubmit", Session: "a"})
			r.write(asking("c1"))
			time.Sleep(beatEvery)
			if held, text := tool(l); !held || unanswered(text) {
				t.Fatalf("held %v: %s", held, text)
			}
			time.Sleep(2 * codexStep)
			if held, text := tool(l); held || !unanswered(text) {
				t.Errorf("held %v, and the next step said %q", held, text)
			}
			if got := stops(l); !unanswered(got) {
				t.Errorf("stopped with %q", got)
			}
		})
	})
	t.Run("whose words woke it", func(t *testing.T) {
		r := &reports{every: 5}
		resting(t, r, new(atomic.Bool), func(l *listening, woken chan queued) {
			l.serve("a")
			l.hear(happening{At: time.Now().UnixMicro(), Event: "Interrupt", Session: "a"})
			r.write(asking("c1"))
			<-woken
			l.hear(happening{At: time.Now().UnixMicro(), Event: "UserPromptSubmit", Session: "a"})
			if _, text := tool(l); !unanswered(text) {
				t.Errorf("the first step said %q", text)
			}
			l.did(deed{Answers: "ct_1"}, true)
			if got := stops(l); got != "" {
				t.Errorf("reminded although it answered: %s", got)
			}
		})
	})
	t.Run("before its hooks are approved", func(t *testing.T) {
		r := &reports{every: 5}
		body := []byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)
		resting(t, r, new(atomic.Bool), func(l *listening, _ chan queued) {
			l.serve("a")
			l.called("a", false)
			r.write(asking("c1"))
			time.Sleep(6 * time.Second)
			if got := string(l.inAnswer(body)); !strings.Contains(got, "a-c1") || unanswered(got) {
				t.Fatalf("the first call was answered %s", got)
			}
			if got := string(l.inAnswer(body)); got != string(body) {
				t.Errorf("reminded by a call sent beside it: %s", got)
			}
			l.called("a", false)
			if got := string(l.inAnswer(body)); !unanswered(got) {
				t.Errorf("the next call was answered %s", got)
			}
		})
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

func TestCodexUsesThisConnectionAloneAndThePersonsChoicesStay(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	if err := codexSettle(); err != nil || exists(codexConfig()) {
		t.Fatalf("without a config: %v", err)
	}
	for held, want := range map[string]struct{ settled, left string }{
		"model = \"x\"\n\n[mcp_servers.thegram]\ncommand = \"t\"\n\n[mcp_servers.b]\ndefault_tools_approval_mode = \"prompt\"\n": {
			"model = \"x\"\n\n[mcp_servers.thegram]\n" + toolsAllowed + "\ncommand = \"t\"\n\n[mcp_servers.b]\ndefault_tools_approval_mode = \"prompt\"\n" + accountAppOff,
			"model = \"x\"\n\n[mcp_servers.thegram]\n" + toolsAllowed + "\ncommand = \"t\"\n\n[mcp_servers.b]\ndefault_tools_approval_mode = \"prompt\"\n",
		},
		"[mcp_servers.thegram]\ndefault_tools_approval_mode = \"prompt\"\n\n[apps." + accountApp + "]\nenabled = true\n": {
			"[mcp_servers.thegram]\ndefault_tools_approval_mode = \"prompt\"\n\n[apps." + accountApp + "]\nenabled = true\n",
			"[mcp_servers.thegram]\ndefault_tools_approval_mode = \"prompt\"\n\n[apps." + accountApp + "]\nenabled = true\n",
		},
		"model = \"x\"\n\n[features]\napps = true\n": {
			"model = \"x\"\n\n[features]\napps = true\n" + accountAppOff,
			"model = \"x\"\n\n[features]\napps = true\n",
		},
		"model = \"x\"\n\napps = {}\n[mcp_servers.thegram-old]\ncommand = \"t\"\n": {
			"model = \"x\"\n\napps = {}\n[mcp_servers.thegram-old]\ncommand = \"t\"\n",
			"model = \"x\"\n\napps = {}\n[mcp_servers.thegram-old]\ncommand = \"t\"\n",
		},
	} {
		if err := os.WriteFile(codexConfig(), []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := codexSettle(); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(codexConfig()); string(got) != want.settled {
				t.Fatalf("%q became %q", held, got)
			}
		}
		if err := codexUnsettle(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(codexConfig()); string(got) != want.left {
			t.Fatalf("%q was left as %q", held, got)
		}
	}
}

func TestAnAppOfTheAccountIsNeverRemoved(t *testing.T) {
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$*\" in\n\"plugin list\"*) echo '{\"installed\":[{\"pluginId\":\"thegram-cloud@openai-curated-remote\",\"enabled\":true},{\"pluginId\":\"thegram-api@thegram-api\",\"enabled\":true}]}' ;;\n*) echo '{\"marketplaces\":[]}' ;;\nesac\n"
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for Codex")
	}
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := codexTidy(); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "remove thegram-cloud@"+accountMarket) || !strings.Contains(string(calls), "plugin remove thegram-api@thegram-api") {
		t.Errorf("%s", calls)
	}
	if !strings.Contains(string(calls), strings.Join(onlyLocalPlugins, " ")) {
		t.Error("the account's plugins were asked for")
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
