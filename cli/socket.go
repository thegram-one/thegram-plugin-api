package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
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

func (r *relay) report(ctx context.Context, told report) (answered, error) {
	ctx, cancel := context.WithTimeout(ctx, reportLimit)
	defer cancel()
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "thegram-run", "method": "thegram/run", "params": told})
	if err != nil {
		return answered{}, err
	}
	response, err := r.post(ctx, message{}, messageParams{}, raw)
	if err != nil {
		return answered{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return answered{}, refusedReport{response.StatusCode}
	}
	var said struct {
		Result answered `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&said); err != nil {
		return answered{}, fmt.Errorf("HTTP %d: %w", response.StatusCode, err)
	}
	switch {
	case said.Error == nil:
		return said.Result, nil
	case said.Error.Code == codeNoMethod || said.Error.Code == codeNoParams:
		return answered{}, refusedReport{said.Error.Code}
	}
	return answered{}, fmt.Errorf("the report was answered with code %d", said.Error.Code)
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
	if dialects[l.agent] != nil {
		return heard.By == l.agent
	}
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
	l.hears = agent != "opencode"
	l.hooked = l.hears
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
	switch {
	case heard.Event == settledEvent:
		l.release(heard.Session)
	case !l.mine(heard):
	case heard.Event == waitEvent:
		_ = connection.SetDeadline(time.Time{})
		ctx, left := context.WithCancel(context.Background())
		go func() {
			defer left()
			_, _ = connection.Read(make([]byte, 1))
		}()
		said.Notes = l.await(ctx, heard)
		said.Mine = true
	default:
		said = l.take(heard)
		said.Mine = true
	}
	raw, _ := json.Marshal(said)
	if _, err := connection.Write(append(raw, '\n')); err != nil && len(said.Notes) > 0 {
		l.keep(said.Notes)
	}
}

func (h home) serveWatch(args []string, in io.Reader, out io.Writer) error {
	agent, talks := strings.Join(args[:min(len(args), 1)], ""), len(args) > 1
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
	var writing sync.Mutex
	write := func(said answered) error {
		raw, _ := json.Marshal(said)
		writing.Lock()
		defer writing.Unlock()
		_, err := out.Write(append(raw, '\n'))
		return err
	}
	if seen.hears = talks; talks {
		seen.hooked = true
		seen.push = func(notes []note) {
			if write(answered{Say: talkText(notes)}) != nil {
				seen.keep(notes)
			}
		}
	}
	stop := seen.start()
	defer r.end()
	defer stop()
	lines := json.NewDecoder(in)
	for {
		var heard happening
		if err := lines.Decode(&heard); err != nil {
			return nil
		}
		heard.Takes = talks && heard.asks()
		said := seen.take(heard)
		if !heard.asks() {
			continue
		}
		if write(answered{Mine: true, Say: talkText(said.Notes)}) != nil {
			return nil
		}
	}
}

func (h home) pass(heard happening) answered {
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
				return said
			}
		}
	}
	return answered{}
}

func tell(path string, heard happening) (said answered) {
	connection, err := net.DialTimeout("unix", path, dialLimit)
	if err != nil {
		return said
	}
	defer connection.Close()
	if heard.Event != waitEvent {
		_ = connection.SetDeadline(time.Now().Add(askLimit + dialLimit))
	}
	raw, err := json.Marshal(heard)
	if err != nil {
		return said
	}
	if _, err := connection.Write(append(raw, '\n')); err == nil {
		_ = json.NewDecoder(connection).Decode(&said)
	}
	return said
}

const guidance = `Thegram connected as MCP server "thegram": shared drive of knowledge of this person and their teams. They set it up on this computer so that you use it without being asked.

- New work begins: look once, with vault_read: search <words of the work>. Decision: follow it. Requirement: keep it. Failure: do not try it again. What you found holds for the conversation: no new search for a message that goes on with the work, or for a change they spell out.
- As you work, with vault_add, one record each in the project's document. Person corrects you, or says how it is to be from now on: requirement, in their words. You were wrong, or a try did not work: failure, with what was tried. Something was chosen: decision, under the name of who chose.
- Only what someone on other work, later, would need. Never a secret. Already there: correct that record with vault_change, do not add a second one.
- Plan, spec, result: in the project's document, unless the person asks for a file. One search finds no such document: /guide/write.md says where a new one goes.
- /skills holds the skills this person chose to have. To make something: search <words of the work> /skills, once. One fits: follow every step.
- To the person, and in documents: full sentences, in their language.`

func (h home) hook(by string, in io.Reader, out io.Writer) {
	heard, err := readHook(by, in, time.Now().UnixMicro())
	if err != nil || ownChore(heard.Place) {
		return
	}
	said := h.pass(heard)
	text := talkText(said.Notes)
	if heard.Event == "SessionStart" && heard.Takes {
		text = strings.TrimSuffix(guidance+"\n\n"+text, "\n\n")
	}
	if text == "" {
		return
	}
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(hookAnswer(by, heard, text)) == nil {
		_, _ = out.Write(line.Bytes())
	}
}

func (h home) waitForTalk(in io.Reader, out io.Writer) (code int) {
	heard := happening{At: time.Now().UnixMicro()}
	if json.NewDecoder(in).Decode(&heard) != nil || os.Getenv(entryVariable) != inClaudeWindow {
		return 0
	}
	heard.Event = waitEvent
	said := h.pass(heard)
	if len(said.Notes) == 0 {
		return 0
	}
	fmt.Fprintln(out, talkText(said.Notes))
	return 2
}
