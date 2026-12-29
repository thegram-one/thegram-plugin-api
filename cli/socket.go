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
		if write(answered{Mine: true, Held: said.Held, Say: stopText(said)}) != nil {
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

const guidance = `Thegram is connected as the MCP server "thegram": this person's memory and the task list their agents share. They connected it so that you work from it without being told to.
When a message asks you to get something done, start with Thegram:
1. Read vault_skill {"path":"skills/thegram-cloud/WORK.md"} once in this conversation and do as it says.
2. See how this kind of work is done here: vault_skill with query, the words of the work in any language, finds its skill, the best first; read the one that fits and do every step. When the answer to taking or adding a task already names a skill, read that one: no search is needed.
3. Look up what was decided about it: vault_query, shape find.
4. Before you begin the work, hold one task for it, so that others see who is at it: the open one that covers it, or a new one in the project's document (status active, their words in asked). One search for the project's document is enough: when it finds none, the project is new here, and you make one. Choose first whose it is, a personal vault or a team's, then the folder in that vault that holds documents of the same kind; make a new folder only when none fits. Close it yourself (status completed) as soon as its criterion is met.
Plans, specs, decisions and results are written in the project's Thegram document, not in a file on this computer, unless the person asks for a file.
A message that only needs an answer needs no task: look up what Thegram knows about it and answer.`

const reminderText = `This session still holds work in Thegram:
{tasks}
For each one: criterion met, close it now with vault_change (status completed, its steps set). Not going on with it, set it back to open with a one-line comment for the next reader. Waiting for the person's answer or still in the middle of it, leave it and finish.`

func stopText(said answered) string {
	parts := []string{talkText(said.Notes), reminder(said.Held)}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), "\n\n")
}

func reminder(held []heldTask) string {
	if len(held) == 0 {
		return ""
	}
	lines := make([]string, len(held))
	for at, each := range held {
		lines[at] = fmt.Sprintf("- %s (%s)", each.Title, each.Ref)
	}
	return strings.Replace(reminderText, "{tasks}", strings.Join(lines, "\n"), 1)
}

func (h home) hook(by string, in io.Reader, out io.Writer) {
	heard, err := readHook(by, in, time.Now().UnixMicro())
	if err != nil || ownChore(heard.Place) {
		return
	}
	said := h.pass(heard)
	text := stopText(said)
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
