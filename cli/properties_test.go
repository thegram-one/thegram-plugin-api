package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tailscale/hujson"
)

func seeded(seed int) *rand.Rand { return rand.New(rand.NewPCG(uint64(seed), 1)) }

func answering(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestEveryCallIsAnsweredOnceUnlessItWasCancelled(t *testing.T) {
	const calls, numbers = 30, 3
	for seed := range 40 {
		synctest.Test(t, func(t *testing.T) {
			var mu sync.Mutex
			random := seeded(seed)
			inside, in := io.Pipe()
			pending := map[int]int{}
			cancelled := map[int]bool{}
			answers := make([]int, calls+1)
			sent := 0
			next := func(id int) {
				mu.Lock()
				number := 0
				if sent < calls && pending[id] == 0 {
					sent++
					number, pending[id] = sent, sent
				}
				mu.Unlock()
				if number > 0 {
					_, _ = io.WriteString(in, call(id, strconv.Itoa(number))+"\n")
				}
			}
			bot := newRelay("http://thegram.test", "claude", fixed("good"), writer(func(raw []byte) {
				var said struct {
					ID     int
					Result struct{ Call int }
				}
				if err := json.Unmarshal(raw, &said); err != nil || said.Result.Call == 0 {
					t.Errorf("%s: %v", raw, err)
				}
				mu.Lock()
				answers[said.Result.Call]++
				if pending[said.ID] == said.Result.Call {
					pending[said.ID] = 0
				}
				again := random.IntN(2) == 0
				mu.Unlock()
				if again {
					next(said.ID)
					synctest.Wait()
				}
			}))
			began := time.Now()
			bot.client.Transport = transport(func(request *http.Request) (*http.Response, error) {
				if request.Method == http.MethodDelete {
					return answering(http.StatusNoContent, ""), nil
				}
				var heard struct {
					ID     int
					Params struct{ Name string }
				}
				_ = json.NewDecoder(request.Body).Decode(&heard)
				number, _ := strconv.Atoi(heard.Params.Name)
				beat := time.Since(began)/time.Second + time.Duration(1+number%4)
				select {
				case <-time.After(time.Until(began.Add(beat*time.Second + time.Duration(number)*time.Millisecond))):
					return answering(http.StatusOK, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"call":%d}}`, heard.ID, number)), nil
				case <-request.Context().Done():
					return nil, request.Context().Err()
				}
			})
			done := make(chan error, 1)
			go func() { done <- bot.serve(t.Context(), inside) }()
			time.Sleep(time.Millisecond / 2)
			for range 3 * calls {
				mu.Lock()
				id, rest := 1+random.IntN(numbers), time.Duration(random.IntN(1500))*time.Millisecond
				held, gives := pending[id], random.IntN(4) == 0
				if gives = gives && held != 0; gives {
					cancelled[held], pending[id] = true, 0
				}
				mu.Unlock()
				if gives {
					fmt.Fprintf(in, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`+"\n", id)
				}
				next(id)
				synctest.Wait()
				time.Sleep(rest)
			}
			time.Sleep(10 * time.Second)
			in.Close()
			if err := <-done; err != nil {
				t.Error(err)
			}
			for number, got := range answers[1:] {
				if want := map[bool]int{false: 1, true: 0}[cancelled[number+1]]; got != want {
					t.Errorf("seed %d: call %d was answered %d times, not %d", seed, number+1, got, want)
				}
			}
		})
	}
}

func TestAFollowedAgentRestsSoonHoweverItsLastCallEnds(t *testing.T) {
	for name, end := range map[string]func(*http.Request) (*http.Response, error){
		"answered": func(*http.Request) (*http.Response, error) {
			return answering(http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":{}}`), nil
		},
		"refused key": func(*http.Request) (*http.Response, error) { return answering(http.StatusUnauthorized, ""), nil },
		"bad gateway": func(*http.Request) (*http.Response, error) {
			return answering(http.StatusBadGateway, "<html>"), nil
		},
		"unreachable": func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") },
		"cancelled": func(request *http.Request) (*http.Response, error) {
			<-request.Context().Done()
			return nil, request.Context().Err()
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			r := &reports{}
			bot := newRelay("http://thegram.test", "hermes", fixed("good"), io.Discard)
			bot.client.Transport = transport(func(request *http.Request) (*http.Response, error) {
				var sent struct {
					Method string
					Params report
				}
				if request.Method != http.MethodDelete {
					_ = json.NewDecoder(request.Body).Decode(&sent)
				}
				if sent.Method == toolCall {
					time.Sleep(3 * time.Second)
					return end(request)
				}
				_, _ = r.send(request.Context(), sent.Params)
				return answering(http.StatusOK, `{"jsonrpc":"2.0","id":1,"result":{}}`), nil
			})
			bot.follow()
			inside, in := io.Pipe()
			done := make(chan error, 1)
			go func() { done <- bot.serve(t.Context(), inside) }()
			_, _ = io.WriteString(in, call(1, "x")+"\n")
			time.Sleep(10 * time.Second)
			_, _ = io.WriteString(in, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`+"\n")
			time.Sleep(followRest + 2*beatEvery)
			if got := r.states(); got[0] != "working thegram" || got[len(got)-1] != idle {
				t.Errorf("%s: told %q", name, got)
			}
			in.Close()
			<-done
		})
	}
}

type exchange struct {
	agent     *activity
	mail      []note
	heard     []string
	answer    []note
	phase     int
	carried   [2][]note
	delivered map[string]int
	written   int
}

func (e *exchange) steps() map[string]func() {
	steps := map[string]func(){}
	if e.written < 2 {
		steps["a comment is written"] = func() {
			e.written++
			e.mail = append(e.mail, said("c"+strconv.Itoa(e.written)))
		}
	}
	switch e.phase {
	case 0:
		steps["a report leaves"] = func() { e.heard, e.phase = e.agent.unheard(), 1 }
	case 1:
		reach := func() {
			e.mail = slices.DeleteFunc(slices.Clone(e.mail), func(each note) bool { return slices.Contains(e.heard, each.ID) })
			e.answer = slices.Clone(e.mail)
		}
		steps["the report is lost"] = func() { e.phase = 0 }
		steps["the server takes it"] = func() { reach(); e.phase = 2 }
		steps["its answer is lost"] = func() { reach(); e.phase = 0 }
	case 2:
		steps["its answer arrives"] = func() { e.agent.absorb(answered{Notes: e.answer}, e.heard); e.phase = 0 }
	}
	for at := range e.carried {
		if len(e.carried[at]) == 0 {
			steps[fmt.Sprint("hook takes ", at)] = func() { e.carried[at] = e.agent.hand() }
			continue
		}
		steps[fmt.Sprint("hook delivers ", at)] = func() {
			for _, each := range e.carried[at] {
				e.delivered[each.ID]++
			}
			e.agent.passed(e.carried[at], true)
			e.carried[at] = nil
		}
		steps[fmt.Sprint("hook dies ", at)] = func() { e.agent.passed(e.carried[at], false); e.carried[at] = nil }
	}
	return steps
}

func (e *exchange) state() string {
	carried := []string{fmt.Sprint(ids(e.carried[0])), fmt.Sprint(ids(e.carried[1]))}
	slices.Sort(carried)
	heard := slices.Sorted(slices.Values(e.heard))
	if e.phase == 0 {
		heard, e.answer = nil, nil
	}
	return fmt.Sprint(ids(e.agent.notes), e.agent.given, ids(e.mail), heard, ids(e.answer), e.phase, carried, e.delivered, e.written)
}

func played(path []string) *exchange {
	e := &exchange{agent: newActivity(nil), delivered: map[string]int{}}
	for _, step := range path {
		e.steps()[step]()
	}
	return e
}

func TestNoOrderOfEventsLosesOrRepeatsAComment(t *testing.T) {
	known := map[string]bool{}
	for paths := [][]string{nil}; len(paths) > 0; {
		path := paths[0]
		paths = paths[1:]
		e := played(path)
		if known[e.state()] {
			continue
		}
		known[e.state()] = true
		for at := range e.written {
			id := "c" + strconv.Itoa(at+1)
			waits := slices.Contains(ids(e.mail), id)
			if e.delivered[id] > 1 || !waits && e.delivered[id] == 0 {
				t.Fatalf("%s was delivered %d times, still on the server: %v, after %q", id, e.delivered[id], waits, path)
			}
		}
		for step := range e.steps() {
			paths = append(paths, append(slices.Clone(path), step))
		}
		for _, step := range []string{"hook delivers 0", "hook delivers 1", "its answer arrives", "the report is lost", "a report leaves", "the server takes it", "its answer arrives", "hook takes 0", "hook delivers 0", "a report leaves", "the server takes it"} {
			if do := e.steps()[step]; do != nil {
				do()
			}
		}
		if len(e.mail) > 0 {
			t.Fatalf("%v stay on the server after %q", ids(e.mail), path)
		}
	}
	t.Logf("%d states", len(known))
}

func TestAStoppedAgentIsAtWorkOnlyWhenItWasToldToGoOn(t *testing.T) {
	for seconds := range 10 {
		r := &reports{held: []heldTask{{"work/shop.gram#t-1", "Fix the cart"}}}
		r.write(said("c1"))
		slow := time.Duration(seconds)*time.Second + time.Millisecond
		synctest.Test(t, func(t *testing.T) {
			a := newActivity(func(ctx context.Context, told report) (answered, error) {
				time.Sleep(slow)
				return r.send(ctx, told)
			})
			end := a.start()
			a.hear(happening{At: 1, Event: "UserPromptSubmit"})
			time.Sleep(time.Minute / 2)
			goesOn := func(at int64) bool {
				got := a.take(happening{At: at, Event: "Stop", Takes: true})
				a.passed(got.Notes, true)
				time.Sleep(time.Minute / 2)
				told, _ := a.current()
				if on := len(got.Held)+len(got.Notes) > 0; on != (told.State == working) {
					t.Errorf("a server that takes %v: told to go on %v, shown %s", slow, on, told.State)
				}
				return len(got.Held) > 0
			}
			first := goesOn(2)
			slow = 0
			a.hear(happening{At: 3, Event: "UserPromptSubmit"})
			if goesOn(4) == first {
				t.Errorf("reminded at the first stop: %v, and the same at the second", first)
			}
			end()
		})
	}
}

func TestWhatIsShownDoesNotDependOnTheOrderOfTheSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shows := map[string]int{}
		for range 100 {
			a := newActivity(nil)
			began := time.Now()
			a.turns["old"] = &turn{heard: began.Add(-toolLimit - time.Second), state: working, what: "command", tool: true}
			a.turns["new"] = &turn{heard: began.Add(-thinkLimit - time.Second), state: working, what: "thinking"}
			a.helpers = []helper{{"h1", "explorer", working, "read"}}
			told, _ := a.current()
			shows[told.State+" "+told.What]++
		}
		if len(shows) != 1 {
			t.Errorf("shown %v", shows)
		}
	})
}

func TestTheServerAsksForReportsOnlyWithinTheLimits(t *testing.T) {
	for _, every := range []int{math.MinInt, -1, 0, 1, 2, 3, 59, 60, 61, math.MaxInt32, math.MaxInt64/int(time.Second) + 1, math.MaxInt} {
		a := newActivity(nil)
		a.absorb(answered{Every: every}, nil)
		want := beatEvery
		if every > 0 && every < 60 {
			want = max(soonest, time.Duration(every)*time.Second)
		}
		if a.next() != want {
			t.Errorf("%d seconds became %v, not %v", every, a.next(), want)
		}
	}
}

func servedName(header string) string {
	header = textproto.TrimString(header)
	encoded, is := strings.CutPrefix(header, "=?base64?")
	if encoded, ends := strings.CutSuffix(encoded, "?="); is && ends {
		raw, _ := base64.StdEncoding.DecodeString(encoded)
		return string(raw)
	}
	if strings.ContainsFunc(header, func(letter rune) bool { return letter < 0x20 || letter > 0x7e }) {
		return "refused"
	}
	return header
}

func TestTheServerReadsTheNameThatWasCalled(t *testing.T) {
	letters := []string{"", "\x00", "\t", "\n", " ", "a", "=", "?", "~", "\x7f", "é", "일", "=?base64?", "?=", "YQ=="}
	for _, one := range letters {
		for _, two := range letters {
			for _, three := range letters {
				for _, four := range letters {
					if name := one + two + three + four; servedName(headerText(name)) != name {
						t.Fatalf("%q was read as %q", name, servedName(headerText(name)))
					}
				}
			}
		}
	}
}

type writing struct {
	*rand.Rand
	strict bool
}

func seededText(seed int) writing {
	random := seeded(seed)
	return writing{random, random.IntN(3) == 0}
}

func (w writing) pick(all ...string) string { return all[w.IntN(len(all))] }

func (w writing) gap(line bool) string {
	gap := w.pick("", "", " ", "\t", "\n  ", "\r\n\t")
	if w.strict {
		return gap
	}
	gap += w.pick("", "", " /* note */ ", "/*,}*/")
	if line {
		gap += w.pick("", "", "  // \"why\": {\n", "\n// last\n")
	}
	return gap
}

func (w writing) member(name, value string) string {
	return `"` + name + `"` + w.gap(false) + ":" + w.gap(false) + value
}

func (w writing) list(open, end string, each ...string) string {
	w.Shuffle(len(each), func(one, other int) { each[one], each[other] = each[other], each[one] })
	for at := range each {
		each[at] = w.gap(true) + each[at] + w.gap(true)
	}
	if text := strings.Join(each, ","); len(each) == 0 || w.strict || w.IntN(3) > 0 {
		return open + text + w.gap(true) + end
	}
	return open + strings.Join(each, ",") + "," + w.gap(true) + end
}

func plainJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	document, err := hujson.Parse(bytes.Clone(raw))
	if err != nil {
		t.Fatalf("%v:\n%s", err, raw)
	}
	document.Standardize()
	var held map[string]any
	if err := json.Unmarshal(document.Pack(), &held); err != nil {
		t.Fatalf("%v:\n%s", err, raw)
	}
	return held
}

func without(held map[string]any, keys ...string) map[string]any {
	left := maps.Clone(held)
	if len(keys) == 1 {
		delete(left, keys[0])
		return left
	}
	inner, _ := left[keys[0]].(map[string]any)
	if left[keys[0]] = without(inner, keys[1:]...); len(left[keys[0]].(map[string]any)) == 0 {
		delete(left, keys[0])
	}
	return left
}

func notesIn(raw []byte) (count int) {
	for _, note := range []string{"/* note */", "/*,}*/", "/* in */", "// \"why", "// last"} {
		count += bytes.Count(raw, []byte(note))
	}
	return count
}

func sameButOurs(t *testing.T, seed int, held []byte, keys []string, later ...[]byte) {
	t.Helper()
	want := fmt.Sprint(without(plainJSON(t, held), keys...))
	for _, each := range later {
		if got := fmt.Sprint(without(plainJSON(t, each), keys...)); got != want || notesIn(each) != notesIn(held) || json.Valid(held) && !json.Valid(each) {
			t.Fatalf("seed %d:\n%s\nbecame\n%s", seed, held, each)
		}
	}
}

func TestAConfigKeepsEverythingThatIsNotOurs(t *testing.T) {
	keys := []string{"mcpServers", serverName}
	put := func(document *hujson.Value, indent string) error {
		return putMember(document, indent, 1, map[string]string{"command": "x"}, keys...)
	}
	for seed := range 4000 {
		text := seededText(seed)
		servers := []string{text.member("a", text.pick(`{"url": "u"}`, "{\"url\": \"u\""+text.gap(false)+"}")), text.member("b", "[1, 2]"), text.member("c/~", "null")}[:text.IntN(4)]
		ours := text.IntN(3) == 0
		if ours {
			servers = append(servers, `"thegram": {"url": "old"}`)
		}
		members := []string{text.member("theme", `"x"`), text.member("z", "{}")}[:text.IntN(3)]
		if len(servers) > 0 || text.IntN(2) == 0 {
			members = append(members, text.member(keys[0], text.list("{", "}", servers...)))
		}
		held := []byte(text.gap(true) + text.list("{", "}", members...) + text.gap(true))
		connected := after(t, held, put)
		if again := after(t, connected, put); !bytes.Equal(again, connected) {
			t.Fatalf("seed %d: connecting twice changed\n%s\nto\n%s", seed, connected, again)
		}
		if got := plainJSON(t, connected); got[keys[0]].(map[string]any)[keys[1]].(map[string]any)["command"] != "x" {
			t.Fatalf("seed %d: not connected:\n%s", seed, connected)
		}
		removed := after(t, connected, takeMember(keys...))
		sameButOurs(t, seed, held, keys, connected, removed)
		if !ours && len(servers) > 0 && !bytes.Equal(removed, held) {
			t.Fatalf("seed %d: a trace was left:\n%q\nremoved:\n%q", seed, held, removed)
		}
		if left := after(t, removed, takeMember(keys...)); !bytes.Equal(left, removed) {
			t.Fatalf("seed %d: still there:\n%s", seed, removed)
		}
	}
}

func TestHooksKeepEverythingThatIsNotOurs(t *testing.T) {
	h := home{"/u/.thegram"}
	ours := `{"hooks": [{"type": "command", "command": ` + string(quoted(h.hookCommand())) + `}]}`
	events := []string{"PreToolUse", "Stop", "Notification"}
	for seed := range 4000 {
		text := seededText(seed)
		var lists []string
		clean := true
		for _, event := range events[:text.IntN(4)] {
			groups := []string{`{"hooks": [{"command": "mine"}]}`, `{"matcher": "x"}`}[:text.IntN(3)]
			if text.IntN(3) == 0 {
				groups = append(groups, ours)
				clean = false
			}
			clean = clean && len(groups) > 0
			lists = append(lists, `"`+event+`": `+text.list("[", "]", groups...))
		}
		members := []string{text.member("theme", `"x"`), text.member("z", "{}")}[:text.IntN(3)]
		if len(lists) > 0 {
			members = append(members, `"hooks": `+text.list("{", "}", lists...))
		}
		held := []byte(text.gap(true) + text.list("{", "}", members...) + text.gap(true))
		wanted := events[:1+text.IntN(2)]
		put := func(document *hujson.Value, indent string) error { return h.putHooksIn(document, indent, wanted, true) }
		hooked := after(t, held, put)
		if again := after(t, hooked, put); !bytes.Equal(again, hooked) {
			t.Fatalf("seed %d: hooking twice changed\n%s\nto\n%s", seed, hooked, again)
		}
		dropped := after(t, hooked, func(document *hujson.Value, _ string) error { h.takeHooks(document, nil); return nil })
		if bytes.Contains(dropped, []byte("/u/.thegram")) || bytes.Count(hooked, []byte(`"asyncRewake"`)) != map[bool]int{true: 1}[slices.Contains(wanted, "Stop")] {
			t.Fatalf("seed %d:\n%s\nhooked:\n%s\ndropped:\n%s", seed, held, hooked, dropped)
		}
		if left := fmt.Sprint(othersHooks(t, dropped)); left != fmt.Sprint(othersHooks(t, held)) || left != fmt.Sprint(othersHooks(t, hooked)) {
			t.Fatalf("seed %d:\n%s\nhooked:\n%s\ndropped:\n%s", seed, held, hooked, dropped)
		}
		sameButOurs(t, seed, held, []string{"hooks"}, hooked, dropped)
		if clean && len(members) > 0 && !bytes.Equal(dropped, held) {
			t.Fatalf("seed %d: a trace was left:\n%q\ndropped:\n%q", seed, held, dropped)
		}
	}
}

func othersHooks(t *testing.T, raw []byte) map[string][]any {
	t.Helper()
	left := map[string][]any{}
	hooks, _ := plainJSON(t, raw)["hooks"].(map[string]any)
	for event, groups := range hooks {
		for _, each := range groups.([]any) {
			if !strings.Contains(fmt.Sprint(each), "/u/.thegram") {
				left[event] = append(left[event], each)
			}
		}
	}
	return left
}

func after(t *testing.T, raw []byte, edit change) []byte {
	t.Helper()
	next, err := edited(raw, edit)
	if err != nil {
		t.Fatalf("%v:\n%s", err, raw)
	}
	return next
}

func rewritten(text string) map[string]string {
	var plain bytes.Buffer
	encoder := json.NewEncoder(&plain)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(text)
	return map[string]string{"this program": string(quoted(text)), "Node.js": strings.TrimSpace(plain.String()), "Python": strconv.QuoteToASCII(text)}
}

func TestOurEntriesAreKnownHoweverAnAgentWritesThem(t *testing.T) {
	for _, folder := range []string{"plain", "a&b", "<c>", "김민지", "it's"} {
		h := home{"/u/" + folder + "/.thegram"}
		path := filepath.Join(t.TempDir(), "settings.json")
		for by, program := range rewritten(h.program()) {
			for _, command := range []string{program, "[" + program + `, "mcp"]`} {
				if got := (&entry{Command: json.RawMessage(command)}).link(h); got != linked {
					t.Errorf("%s of %s: %d", command, by, got)
				}
			}
			if other := (&entry{Command: json.RawMessage(program)}).link(home{"/u/other/.thegram"}); other == linked {
				t.Errorf("%s is taken for another program", program)
			}
		}
		for by, command := range rewritten(h.hookCommand()) {
			if err := os.WriteFile(path, []byte(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": `+command+`}]}]}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := h.dropHooks(path); err != nil {
				t.Fatal(err)
			}
			if left, _ := os.ReadFile(path); strings.TrimSpace(string(left)) != "{}" {
				t.Errorf("%s left %s", by, left)
			}
		}
	}
}

func TestHooksAreRefusedForEveryLetterAShellWouldRead(t *testing.T) {
	for _, letter := range unsafeInHooks {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := (home{"/u/a" + string(letter) + "b/.thegram"}).putHooks(path, []string{"Stop"}, true); err == nil || exists(path) {
			t.Errorf("%q: %v", letter, err)
		}
	}
}

func TestAClockThatWasWrongHoldsNothingUp(t *testing.T) {
	h := home{t.TempDir()}
	for _, off := range []time.Duration{0, time.Minute, updateEvery - time.Minute, updateEvery + time.Minute, 24 * time.Hour, 10 * 365 * 24 * time.Hour} {
		for _, at := range []time.Time{time.Now().Add(off), time.Now().Add(-off)} {
			if due := (updateState{CheckedAt: at}).due(); due != (off >= updateEvery) {
				t.Errorf("checked at %v: due %v", at, due)
			}
			unlock, err := h.lockUpdates()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(h.lock(), at, at); err != nil {
				t.Fatal(err)
			}
			if again, err := h.lockUpdates(); (err == nil) != (off > lockLimit) {
				t.Errorf("locked at %v: %v", at, err)
			} else if err == nil {
				again()
			}
			unlock()
		}
	}
	if !(updateState{}).due() {
		t.Error("the first check is not due")
	}
}

func TestOnlyAClaudeWindowIsHeldForComments(t *testing.T) {
	short, err := os.MkdirTemp(shortTemp, "tg")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(short)
	h := home{short}
	listener, err := h.listen(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	l := &listening{activity: newActivity(nil), agent: "claude"}
	go l.accept(listener)
	for _, entry := range []string{"", "sdk-cli", "sdk-ts", "sdk-py", "claude-vscode", "CLI", "cli "} {
		t.Setenv(entryVariable, entry)
		ended := make(chan int, 1)
		go func() { ended <- h.waitForTalk(strings.NewReader(`{"hook_event_name":"Stop"}`), io.Discard) }()
		select {
		case code := <-ended:
			if code != 0 {
				t.Errorf("%q ended with %d", entry, code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q was held", entry)
		}
	}
	l.notes = []note{said("c1")}
	t.Setenv(entryVariable, inClaudeWindow)
	if code := h.waitForTalk(strings.NewReader(`{"hook_event_name":"Stop"}`), io.Discard); code != 2 {
		t.Errorf("a window ended with %d", code)
	}
}
