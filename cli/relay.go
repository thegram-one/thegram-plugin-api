package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	answerLimit = 10 * time.Minute
	drainLimit  = 5 * time.Second
	endLimit    = 3 * time.Second
	codeFailed  = -32000
	codeParse   = -32700
)

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type messageParams struct {
	Name      string          `json:"name"`
	URI       string          `json:"uri"`
	RequestID json.RawMessage `json:"requestId"`
	Meta      struct {
		Version string `json:"io.modelcontextprotocol/protocolVersion"`
		Session string `json:"sessionId"`
		Turn    struct {
			Trigger string `json:"turn_trigger"`
		} `json:"x-codex-turn-metadata"`
	} `json:"_meta"`
}

type relay struct {
	endpoint string
	key      func() (string, error)
	client   *http.Client

	writing sync.Mutex
	out     io.Writer

	session string
	alone   bool
	serves  func(session string, once bool)
	tells   func(body []byte) []byte
	closing func()

	outlived func() bool
	followed *activity
	did      func(conversation string, what deed, stored bool)

	mu      sync.Mutex
	version string
	used    bool
	pending map[string]*context.CancelFunc
}

func sessionID(agent string) string {
	random := make([]byte, 16)
	rand.Read(random)
	return sessionOf(agent, random)
}

func sessionOf(agent string, id []byte) string {
	host, name := "other", agent
	for _, each := range agents {
		if each.id == agent {
			host, name = each.host, each.name
		}
	}
	if name != "" {
		name = "." + base64.RawURLEncoding.EncodeToString([]byte(shown(name)))
	}
	return host + "." + hex.EncodeToString(id) + name
}

func newRelay(server, agent string, key func() (string, error), out io.Writer) *relay {
	return &relay{
		endpoint: strings.TrimSuffix(server, "/") + "/mcp",
		key:      key,
		client:   &http.Client{Timeout: answerLimit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		out:      out,
		session:  sessionID(agent),
		pending:  map[string]*context.CancelFunc{},
	}
}

func (r *relay) serve(ctx context.Context, in io.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	lines := make(chan []byte)
	failed := make(chan error, 1)
	go func() {
		defer close(lines)
		reader := bufio.NewReaderSize(in, 64<<10)
		for {
			line, err := reader.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					failed <- err
				}
				return
			}
		}
	}()
	var running sync.WaitGroup
	for open := true; open; {
		select {
		case line, more := <-lines:
			if open = more; more {
				r.accept(ctx, &running, line)
			}
		case <-ctx.Done():
			open = false
		}
	}
	finished := make(chan struct{})
	go func() { running.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-ctx.Done():
	case <-time.After(drainLimit):
	}
	cancel()
	<-finished
	if r.closing != nil {
		r.closing()
	}
	r.end()
	select {
	case err := <-failed:
		return err
	default:
		return nil
	}
}

func (r *relay) accept(ctx context.Context, running *sync.WaitGroup, line []byte) {
	var sent message
	if json.Unmarshal(line, &sent) != nil {
		r.fail(json.RawMessage("null"), codeParse, "Parse error")
		return
	}
	var params messageParams
	_ = json.Unmarshal(sent.Params, &params)
	if len(sent.ID) == 0 || sent.Method == "" {
		if sent.Method == "notifications/cancelled" {
			r.cancel(params.RequestID)
		}
		return
	}
	if r.alone && sent.Method == "server/discover" {
		r.fail(sent.ID, codeNoMethod, "Method not found")
		return
	}
	if sent.Method == "initialize" {
		r.answer(ctx, sent, params, line)
		return
	}
	if params.Meta.Session != "" && r.serves != nil {
		r.serves(params.Meta.Session, params.Meta.Turn.Trigger == runsOnce)
	}
	call, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.pending[string(sent.ID)] = &cancel
	r.mu.Unlock()
	if r.did != nil && sent.Method == toolCall {
		r.did(params.Meta.Session, deedOf(line), true)
	}
	if r.followed != nil && sent.Method == toolCall {
		r.followed.hear(happening{At: time.Now().UnixMicro(), Event: "PreToolUse", Tool: ownTool})
	}
	running.Go(func() {
		r.answer(call, sent, params, line)
		cancel()
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.pending[string(sent.ID)] == &cancel {
			delete(r.pending, string(sent.ID))
		}
	})
}

func (r *relay) cancel(id json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cancel := r.pending[string(id)]; cancel != nil {
		(*cancel)()
	}
}

func (r *relay) answer(ctx context.Context, sent message, params messageParams, line []byte) {
	stored := false
	defer func() {
		if !stored && r.did != nil && sent.Method == toolCall {
			r.did(params.Meta.Session, deedOf(line), false)
		}
	}()
	response, err := r.post(ctx, sent, params, line)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		r.fail(sent.ID, codeFailed, "Thegram could not be reached: "+err.Error()+". A write may have been stored: repeat it with the same request_id.")
		return
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		r.fail(sent.ID, codeFailed, "Thegram's answer broke off: "+err.Error()+". A write may have been stored: repeat it with the same request_id.")
		return
	}
	if response.StatusCode == http.StatusUnauthorized {
		r.fail(sent.ID, codeFailed, "Thegram refused the API key: it is missing, expired or revoked. Ask the person to run `thegram key` and enter a new one.")
		return
	}
	var said struct {
		Version string `json:"jsonrpc"`
		Result  struct {
			Protocol string `json:"protocolVersion"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &said) != nil || said.Version != "2.0" {
		r.fail(sent.ID, codeFailed, fmt.Sprintf("Thegram answered HTTP %d. Try again in a moment.", response.StatusCode))
		return
	}
	if sent.Method == "initialize" && said.Result.Protocol != "" {
		r.mu.Lock()
		r.version = said.Result.Protocol
		r.mu.Unlock()
	}
	stored = !refusedCall(body)
	if r.followed != nil && sent.Method == toolCall {
		body = r.followed.tellIn(body)
	}
	if r.tells != nil && sent.Method == toolCall {
		body = r.tells(body)
	}
	r.write(body)
}

func (r *relay) post(ctx context.Context, sent message, params messageParams, line []byte) (*http.Response, error) {
	request, err := r.request(ctx, http.MethodPost, bytes.NewReader(line))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	if version := params.Meta.Version; version != "" {
		request.Header.Set("Mcp-Protocol-Version", version)
		request.Header.Set("Mcp-Method", sent.Method)
		if name := params.Name + params.URI; name != "" {
			request.Header.Set("Mcp-Name", headerText(name))
		}
	}
	return r.client.Do(request)
}

func (r *relay) request(ctx context.Context, method string, body io.Reader) (*http.Request, error) {
	key, err := r.key()
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, method, r.endpoint, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", fmt.Sprintf("thegram-cli/%s (%s; %s)", release, runtime.GOOS, runtime.GOARCH))
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.version != "" {
		request.Header.Set("Mcp-Protocol-Version", r.version)
	}
	request.Header.Set("Mcp-Session-Id", r.session)
	r.used = true
	return request, nil
}

func (r *relay) end() {
	r.mu.Lock()
	used := r.used
	r.mu.Unlock()
	if !used || r.outlived != nil && r.outlived() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), endLimit)
	defer cancel()
	request, err := r.request(ctx, http.MethodDelete, nil)
	if err != nil {
		return
	}
	if response, err := r.client.Do(request); err == nil {
		response.Body.Close()
	}
}

func (r *relay) fail(id json.RawMessage, code int, text string) {
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": text}})
	r.write(raw)
}

func (r *relay) write(raw []byte) {
	var line bytes.Buffer
	if json.Compact(&line, raw) != nil {
		return
	}
	line.WriteByte('\n')
	r.writing.Lock()
	defer r.writing.Unlock()
	_, _ = r.out.Write(line.Bytes())
}

func headerText(value string) string {
	for _, letter := range []byte(value) {
		if letter < 0x20 || letter > 0x7e {
			return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(value)) + "?="
		}
	}
	return value
}
