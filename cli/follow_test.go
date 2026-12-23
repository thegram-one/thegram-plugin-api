package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func readAll(t *testing.T, response *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAnAgentWithNoHooksIsShownAndHearsTheCommentsInItsAnswers(t *testing.T) {
	r := &reports{every: 2}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		var sent struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params report          `json:"params"`
		}
		_ = json.NewDecoder(request.Body).Decode(&sent)
		answer := any(map[string]any{"content": []map[string]string{{"type": "text", "text": "the answer"}}, "structuredContent": map[string]int{"n": 1}})
		if sent.Method == "thegram/run" {
			answer, _ = r.send(request.Context(), sent.Params)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": sent.ID, "result": answer})
	}))
	defer server.Close()
	inside, in := io.Pipe()
	out, outside := io.Pipe()
	bot := newRelay(server.URL, "Grok Bot", fixed("good"), outside)
	if name, _ := base64.RawURLEncoding.DecodeString(bot.session[strings.LastIndex(bot.session, ".")+1:]); !strings.HasPrefix(bot.session, "other.") || string(name) != "Grok Bot" {
		t.Errorf("session %q", bot.session)
	}
	bot.follow()
	done := make(chan error, 1)
	go func() { done <- bot.serve(t.Context(), inside); outside.Close() }()
	answers := json.NewDecoder(out)
	ask := func() (texts []string) {
		_, _ = io.WriteString(in, call(1, "vault_read")+"\n")
		var said struct {
			Result struct {
				Content []struct{ Text string }
				Held    map[string]int `json:"structuredContent"`
			}
		}
		if err := answers.Decode(&said); err != nil || said.Result.Held["n"] != 1 {
			t.Fatalf("%+v %v", said, err)
		}
		for _, each := range said.Result.Content {
			texts = append(texts, each.Text)
		}
		return texts
	}
	if got := ask(); !slices.Equal(got, []string{"the answer"}) {
		t.Fatalf("%q", got)
	}
	r.write(said("c1"))
	var got []string
	for deadline := time.Now().Add(20 * time.Second); len(got) < 2 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		got = ask()
	}
	if len(got) != 2 || got[0] != "the answer" || !strings.Contains(got[1], `"request_id":"a-c1"`) {
		t.Fatalf("%q", got)
	}
	if got = ask(); len(got) != 1 {
		t.Errorf("told twice: %q", got)
	}
	in.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if states := r.states(); !strings.HasPrefix(states[0], working) {
		t.Errorf("%q", states)
	}
}

func TestAFollowedAgentRestsSoonAfterItsLastCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &reports{}
		a := newActivity(r.send)
		a.rests = followRest
		stop := a.start()
		a.hear(happening{At: 1, Event: "PreToolUse", Tool: ownTool})
		a.take(happening{At: 2, Event: "PostToolUse", Takes: true})
		time.Sleep(followRest + beatEvery + time.Second)
		if got := r.states(); got[len(got)-1] != idle {
			t.Errorf("%q", got)
		}
		stop()
	})
}

func TestACommentThatFitsNoAnswerWaitsForTheNext(t *testing.T) {
	a := newActivity(nil)
	a.notes = []note{said("c1")}
	refused := []byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"no"}}`)
	if got := a.tellIn(refused); string(got) != string(refused) {
		t.Errorf("%s", got)
	}
	if got := a.tellIn([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`)); !strings.Contains(string(got), "a-c1") {
		t.Errorf("%s", got)
	}
}
