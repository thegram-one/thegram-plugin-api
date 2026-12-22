package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	reportLimit   = 10 * time.Second
	askLimit      = 4 * time.Second
	dialLimit     = time.Second
	socketMost    = 100
	ancestorsMost = 12
	codeNoMethod  = -32601
	codeNoParams  = -32602

	processVariable = "THEGRAM_AGENT_PROCESS"
)

func (r *relay) report(ctx context.Context, told report) ([]heldTask, error) {
	ctx, cancel := context.WithTimeout(ctx, reportLimit)
	defer cancel()
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "thegram-run", "method": "thegram/run", "params": told})
	if err != nil {
		return nil, err
	}
	response, err := r.post(ctx, message{}, messageParams{}, raw)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return nil, refusedReport{response.StatusCode}
	}
	var said struct {
		Result answered `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&said); err != nil {
		return nil, fmt.Errorf("HTTP %d: %w", response.StatusCode, err)
	}
	switch {
	case said.Error == nil:
		return said.Result.Held, nil
	case said.Error.Code == codeNoMethod || said.Error.Code == codeNoParams:
		return nil, refusedReport{said.Error.Code}
	}
	return nil, fmt.Errorf("the report was answered with code %d", said.Error.Code)
}

func startText(whole, part int64) string {
	return strconv.FormatInt(whole, 10) + "." + strconv.FormatInt(part, 10)
}

func agentProcess() int {
	if given, err := strconv.Atoi(os.Getenv(processVariable)); err == nil && given > 1 {
		return given
	}
	return os.Getppid()
}

func alive(process int) bool { return !errors.Is(syscall.Kill(process, 0), syscall.ESRCH) }

func sharedSession(agent, key string, process int) string {
	_, started := lookUp(process)
	computer, _ := os.Hostname()
	digest := sha256.Sum256([]byte(strings.Join([]string{"thegram-run", key, computer, strconv.Itoa(process), started}, "\x00")))
	return sessionOf(agent, digest[:16])
}

func (h home) sockets() string { return filepath.Join(h.dir, "run") }

func (h home) socketsOf(process int) []string {
	paths, _ := filepath.Glob(filepath.Join(h.sockets(), strconv.Itoa(process)+"-*.sock"))
	made := make(map[string]time.Time, len(paths))
	for _, path := range paths {
		if held, err := os.Stat(path); err == nil {
			made[path] = held.ModTime()
		}
	}
	slices.SortFunc(paths, func(one, other string) int { return made[other].Compare(made[one]) })
	return paths
}

func (h home) listen(process int) (net.Listener, error) {
	path := filepath.Join(h.sockets(), fmt.Sprintf("%d-%d.sock", process, os.Getpid()))
	if len(path) > socketMost {
		return nil, fmt.Errorf("%s is too long for a socket", path)
	}
	if err := os.MkdirAll(h.sockets(), 0o700); err != nil {
		return nil, err
	}
	h.sweepSockets()
	return net.Listen("unix", path)
}

func (h home) sweepSockets() {
	held, _ := os.ReadDir(h.sockets())
	for _, each := range held {
		_, own, _ := strings.Cut(strings.TrimSuffix(each.Name(), ".sock"), "-")
		if process, err := strconv.Atoi(own); err != nil || !alive(process) || process == os.Getpid() {
			_ = os.Remove(filepath.Join(h.sockets(), each.Name()))
		}
	}
}

const (
	settledRound = iota
	guessedRound
	folderRound
	anyRound
	rounds
)

const settledEvent = "Settled"

type listening struct {
	*activity
	agent   string
	place   string
	settled func(session string)

	mu     sync.Mutex
	serves string
	sure   bool
}

func (l *listening) mine(heard happening) bool {
	here := realPath(heard.Place) == l.place
	switch l.agent {
	case "opencode":
		return heard.Place == "" || here
	case "codex":
		return heard.Session == "" || l.holds(heard, here)
	}
	return true
}

func (l *listening) holds(heard happening, here bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch heard.Round {
	case settledRound:
		return l.sure && l.serves == heard.Session
	case folderRound, anyRound:
		if l.serves == "" && (here || heard.Round == anyRound) {
			l.serves = heard.Session
		}
	}
	return l.serves == heard.Session
}

func (l *listening) serve(session string) {
	l.mu.Lock()
	known, moved := l.sure && l.serves == session, l.serves != "" && l.serves != session
	l.serves, l.sure = session, true
	l.mu.Unlock()
	if moved {
		l.forget()
	}
	if !known && l.settled != nil {
		go l.settled(session)
	}
}

func (l *listening) release(session string) {
	l.mu.Lock()
	wrong := !l.sure && l.serves == session
	if wrong {
		l.serves = ""
	}
	l.mu.Unlock()
	if wrong {
		l.forget()
	}
}

func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func (h home) watch(r *relay, agent string, process int) {
	listener, err := h.listen(process)
	if err != nil {
		return
	}
	here, _ := os.Getwd()
	l := &listening{activity: newActivity(r.report), agent: agent, place: realPath(here)}
	if agent == "codex" {
		l.settled = func(session string) {
			for _, path := range h.socketsOf(process) {
				if path != listener.Addr().String() {
					tell(path, happening{Event: settledEvent, Session: session})
				}
			}
		}
		r.serves = l.serve
	}
	stop := l.start()
	go l.accept(listener)
	r.closing = func() {
		listener.Close()
		stop()
	}
}

func (l *listening) accept(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		go l.answer(connection)
	}
}

func (l *listening) answer(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(askLimit + dialLimit))
	var heard happening
	if json.NewDecoder(connection).Decode(&heard) != nil {
		return
	}
	var said answered
	if heard.Event == settledEvent {
		l.release(heard.Session)
	} else if said.Mine = l.mine(heard); said.Mine {
		said.Held = l.take(heard)
	}
	raw, _ := json.Marshal(said)
	_, _ = connection.Write(append(raw, '\n'))
}

func (h home) serveWatch(agent string, in io.Reader, out io.Writer) error {
	chosen, err := h.readSettings()
	if err != nil || !chosen.Hooks {
		return err
	}
	key, err := h.readKey()
	if err != nil {
		return err
	}
	signal.Ignore(syscall.SIGPIPE, syscall.SIGINT, syscall.SIGHUP)
	r := newRelay(chosen.Server, agent, h.readKey, io.Discard)
	r.session = sharedSession(agent, key, os.Getppid())
	seen := newActivity(r.report)
	stop := seen.start()
	defer r.end()
	defer stop()
	lines := json.NewDecoder(in)
	for {
		var heard happening
		if err := lines.Decode(&heard); err != nil {
			return nil
		}
		held := seen.take(heard)
		if !heard.asks() {
			continue
		}
		raw, _ := json.Marshal(answered{Mine: true, Held: held})
		if _, err := out.Write(append(raw, '\n')); err != nil {
			return nil
		}
	}
}

func (h home) pass(heard happening) []heldTask {
	process := os.Getppid()
	var paths []string
	for range ancestorsMost {
		if paths = h.socketsOf(process); len(paths) > 0 || process <= 1 {
			break
		}
		process, _ = lookUp(process)
	}
	for heard.Round = range rounds {
		for _, path := range paths {
			if said := tell(path, heard); said.Mine {
				return said.Held
			}
		}
	}
	return nil
}

func tell(path string, heard happening) (said answered) {
	connection, err := net.DialTimeout("unix", path, dialLimit)
	if err != nil {
		return said
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(askLimit + dialLimit))
	raw, err := json.Marshal(heard)
	if err != nil {
		return said
	}
	if _, err := connection.Write(append(raw, '\n')); err == nil {
		_ = json.NewDecoder(connection).Decode(&said)
	}
	return said
}

const guidance = `Thegram is connected as the MCP server "thegram": this person's memory and the task list their agents share. When you are asked to get something done, first look how it is done here (vault_query, shape find), hold one task for the work (status active) and close it yourself (status completed) as soon as its criterion is met. Plans, decisions and results belong in the project's Thegram document. The whole loop: vault_skill {"path":"skills/thegram-cloud/WORK.md"}.`

const reminderText = `This session still holds work in Thegram:
{tasks}
For each one: criterion met, close it now with vault_change (status completed, its steps set). Not going on with it, set it back to open with a one-line comment for the next reader. Waiting for the person's answer or still in the middle of it, leave it and finish.`

func reminder(held []heldTask) string {
	lines := make([]string, len(held))
	for at, each := range held {
		lines[at] = fmt.Sprintf("- %s (%s)", each.Title, each.Ref)
	}
	return strings.Replace(reminderText, "{tasks}", strings.Join(lines, "\n"), 1)
}

func (h home) hook(in io.Reader, out io.Writer) {
	heard := happening{At: time.Now().UnixMicro()}
	if json.NewDecoder(in).Decode(&heard) != nil || ownChore(heard.Place) {
		return
	}
	held := h.pass(heard)
	var answer any
	switch {
	case heard.Event == "SessionStart":
		answer = map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": heard.Event, "additionalContext": guidance}}
	case len(held) > 0:
		answer = map[string]string{"decision": "block", "reason": reminder(held)}
	default:
		return
	}
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(answer) == nil {
		_, _ = out.Write(line.Bytes())
	}
}
