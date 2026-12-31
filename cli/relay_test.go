package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type heard struct {
	method, session, version, rpc, name, auth string
}

type fakeThegram struct {
	*httptest.Server
	mu    sync.Mutex
	heard []heard
	hold  chan struct{}
}

func newFakeThegram(t *testing.T) *fakeThegram {
	f := &fakeThegram{hold: make(chan struct{})}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		f.mu.Lock()
		f.heard = append(f.heard, heard{r.Method + " " + sent.Method, r.Header.Get("Mcp-Session-Id"), r.Header.Get("Mcp-Protocol-Version"), r.Header.Get("Mcp-Method"), r.Header.Get("Mcp-Name"), r.Header.Get("Authorization")})
		f.mu.Unlock()
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Header.Get("Authorization") != "Bearer good":
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case sent.Method == "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25"}}`, sent.ID)
		case sent.Params.Name == "down":
			http.Error(w, "<html>bad gateway</html>", http.StatusBadGateway)
		case sent.Params.Name == "slow":
			select {
			case <-f.hold:
			case <-r.Context().Done():
				return
			}
			fallthrough
		default:
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\n \"id\":%s,\"result\":{}}", sent.ID)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeThegram) calls() []heard {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]heard(nil), f.heard...)
}

type talk struct {
	t    *testing.T
	in   *io.PipeWriter
	out  *bufio.Scanner
	done chan error
	stop context.CancelFunc
}

func startTalk(t *testing.T, f *fakeThegram, key func() (string, error)) *talk {
	inside, in := io.Pipe()
	out, outside := io.Pipe()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		err := newRelay(f.URL, "claude", key, outside).serve(ctx, inside)
		outside.Close()
		done <- err
	}()
	return &talk{t, in, bufio.NewScanner(out), done, stop}
}

func (k *talk) send(line string) {
	k.t.Helper()
	if _, err := io.WriteString(k.in, line+"\n"); err != nil {
		k.t.Fatal(err)
	}
}

func (k *talk) next() string {
	k.t.Helper()
	if !k.out.Scan() {
		k.t.Fatal("no answer")
	}
	return k.out.Text()
}

func fixed(key string) func() (string, error) { return func() (string, error) { return key, nil } }

func call(id int, name string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q}}`, id, name)
}

func TestSessionIsOneFromTheFirstCallToTheEnd(t *testing.T) {
	f := newFakeThegram(t)
	k := startTalk(t, f, fixed("good"))
	k.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	k.next()
	k.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	k.send(call(2, "vault_drive"))
	if got := k.next(); got != `{"jsonrpc":"2.0","id":2,"result":{}}` {
		t.Fatalf("an answer is one line: %q", got)
	}
	k.in.Close()
	if err := <-k.done; err != nil {
		t.Fatal(err)
	}
	calls := f.calls()
	if len(calls) != 3 || calls[2].method != "DELETE " {
		t.Fatalf("heard %+v", calls)
	}
	for _, each := range calls {
		if each.session != calls[0].session || !strings.HasPrefix(each.session, "claude.") || !strings.HasSuffix(each.session, ".Q2xhdWRlIENvZGU") {
			t.Fatalf("session %q of %+v", each.session, calls)
		}
	}
	if calls[1].version != "2025-11-25" || calls[1].rpc != "" {
		t.Fatalf("the call after initialize: %+v", calls[1])
	}
}

func TestStatelessCallNamesItselfInHeaders(t *testing.T) {
	f := newFakeThegram(t)
	k := startTalk(t, f, fixed("good"))
	k.send(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"skill://할 일","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`)
	k.next()
	k.in.Close()
	<-k.done
	if got := f.calls()[0]; got.version != "2026-07-28" || got.rpc != "resources/read" || got.name != "=?base64?c2tpbGw6Ly/tlaAg7J28?=" {
		t.Fatalf("%+v", got)
	}
}

func TestSlowCallHoldsNoOtherAndACancelledOneIsSilent(t *testing.T) {
	f := newFakeThegram(t)
	k := startTalk(t, f, fixed("good"))
	k.send(call(1, "slow"))
	k.send(call(2, "fast"))
	if got := k.next(); !strings.Contains(got, `"id":2`) {
		t.Fatalf("answered first: %s", got)
	}
	k.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	k.send(call(3, "fast"))
	if got := k.next(); !strings.Contains(got, `"id":3`) {
		t.Fatalf("after the cancel: %s", got)
	}
	k.in.Close()
	<-k.done
	if k.out.Scan() {
		t.Fatalf("a cancelled call was answered: %s", k.out.Text())
	}
}

func TestFailuresAreAnswersOfTheirRequest(t *testing.T) {
	f := newFakeThegram(t)
	key := "expired"
	var mu sync.Mutex
	k := startTalk(t, f, func() (string, error) { mu.Lock(); defer mu.Unlock(); return key, nil })
	k.send(call(1, "x"))
	if got := k.next(); !strings.Contains(got, `"id":1`) || !strings.Contains(got, "thegram key") {
		t.Fatalf("refused key: %s", got)
	}
	mu.Lock()
	key = "good"
	mu.Unlock()
	k.send(call(2, "x"))
	if got := k.next(); !strings.Contains(got, `"result"`) {
		t.Fatalf("a replaced key works at once: %s", got)
	}
	k.send(call(3, "down"))
	if got := k.next(); !strings.Contains(got, `"id":3`) || !strings.Contains(got, "HTTP 502") {
		t.Fatalf("bad gateway: %s", got)
	}
	k.send(`{not json`)
	if got := k.next(); !strings.Contains(got, `"id":null`) || !strings.Contains(got, "-32700") {
		t.Fatalf("broken line: %s", got)
	}
	k.send(call(4, strings.Repeat("a", 2<<20)))
	if got := k.next(); !strings.Contains(got, `"id":4`) {
		t.Fatalf("a long line: %.80s", got)
	}
	f.CloseClientConnections()
	f.Listener.Close()
	k.send(call(5, "x"))
	if got := k.next(); !strings.Contains(got, `"id":5`) || !strings.Contains(got, "request_id") {
		t.Fatalf("unreachable: %s", got)
	}
	k.in.Close()
	<-k.done
}

func TestStoppedProgramEndsItsSession(t *testing.T) {
	f := newFakeThegram(t)
	k := startTalk(t, f, fixed("good"))
	k.send(call(1, "x"))
	k.next()
	k.send(call(2, "slow"))
	for len(f.calls()) < 2 {
		time.Sleep(time.Millisecond)
	}
	k.stop()
	<-k.done
	if calls := f.calls(); calls[len(calls)-1].method != "DELETE " {
		t.Fatalf("heard %+v", calls)
	}
}

type stuck struct{ entered chan struct{} }

func (s stuck) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodDelete {
		return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
	}
	close(s.entered)
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestAnUnansweredCallHoldsTheEndOnlyBriefly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelay("http://thegram.test", "codex", fixed("good"), io.Discard)
		entered := make(chan struct{})
		r.client.Transport = stuck{entered}
		began := time.Now()
		if err := r.serve(t.Context(), strings.NewReader(call(1, "x")+"\n")); err != nil {
			t.Fatal(err)
		}
		<-entered
		if took := time.Since(began); took != drainLimit {
			t.Fatalf("took %s", took)
		}
	})
}

func TestNothingIsEndedWhenNothingWasSent(t *testing.T) {
	f := newFakeThegram(t)
	k := startTalk(t, f, fixed("good"))
	k.in.Close()
	<-k.done
	if calls := f.calls(); len(calls) != 0 {
		t.Fatalf("heard %+v", calls)
	}
}
