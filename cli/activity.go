package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	beatEvery    = time.Minute
	reportGap    = 2 * time.Second
	thinkLimit   = 10 * time.Minute
	toolLimit    = 2 * time.Hour
	turnKept     = time.Minute
	refusedPause = time.Hour
	remindGap    = 15 * time.Minute
	helpersMost  = 32
	shownMost    = 80
)

const (
	working = "working"
	waiting = "waiting"
	idle    = "idle"
)

const callEvent = "Call"

type happening struct {
	At      int64  `json:"at"`
	Event   string `json:"hook_event_name"`
	Source  string `json:"source,omitempty"`
	Session string `json:"session_id,omitempty"`
	Tool    string `json:"tool_name,omitempty"`
	Place   string `json:"cwd,omitempty"`
	Helper  string `json:"agent_id,omitempty"`
	Kind    string `json:"agent_type,omitempty"`
	Round   int    `json:"round,omitempty"`
	Takes   bool   `json:"takes,omitempty"`
	Holds   bool   `json:"holds,omitempty"`
}

func (e happening) asks() bool { return e.Event == "Stop" && e.Helper == "" }

func (e happening) state() (state, what string) {
	switch e.Event {
	case "SessionStart":
		if e.Source != "compact" {
			return idle, ""
		}
	case "Stop", "StopFailure", "Interrupt":
		return idle, ""
	case "UserPromptSubmit", "PostToolUse", "PostToolUseFailure":
		return working, "thinking"
	case "PermissionRequest":
		return waiting, "approval"
	case "PreToolUse":
		return toolWord(e.Tool)
	case callEvent:
		return working, "thegram"
	}
	return "", ""
}

func toolWord(tool string) (state, what string) {
	name := strings.ToLower(tool)
	switch {
	case slices.Contains([]string{"askuserquestion", "request_user_input", "ask", "question"}, name):
		return waiting, "question"
	case name == "exitplanmode":
		return waiting, "approval"
	case strings.HasPrefix(name, ownTool):
		return working, "thegram"
	case slices.Contains([]string{"bash", "powershell", "shell", "exec_command", "monitor", "eval"}, name):
		return working, "command"
	case slices.Contains([]string{"edit", "write", "multiedit", "notebookedit", "apply_patch", "ast_edit"}, name):
		return working, "edit"
	case slices.Contains([]string{"read", "grep", "glob", "find", "ls", "lsp"}, name):
		return working, "read"
	case strings.HasPrefix(name, "web"):
		return working, "web"
	case slices.Contains([]string{"task", "agent", "spawn_agent"}, name):
		return working, "helper"
	}
	return working, "tool"
}

func placeOf(dir string) string {
	if user, err := os.UserHomeDir(); dir == "" || err == nil && filepath.Clean(dir) == filepath.Clean(user) {
		return ""
	}
	return shown(strings.Trim(filepath.Base(dir), "./"))
}

func shown(text string) string {
	for len(text) > shownMost {
		_, last := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-last]
	}
	return text
}

type helper struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	What  string `json:"what,omitempty"`
}

type report struct {
	State   string   `json:"state"`
	What    string   `json:"what,omitempty"`
	Place   string   `json:"place,omitempty"`
	Helpers []helper `json:"helpers,omitempty"`
	Hears   bool     `json:"hears,omitempty"`
	Heard   []string `json:"heard,omitempty"`
	Reminds bool     `json:"reminds,omitempty"`
	// Conversation is the same after its agent was closed and opened again, so what it was doing stays its own.
	Conversation string `json:"conversation,omitempty"`
}

// conversationOf names a conversation without telling the server what its agent calls it.
func conversationOf(session string) string {
	if session == "" {
		return ""
	}
	digest := sha256.Sum256([]byte("thegram-conversation\x00" + session))
	return hex.EncodeToString(digest[:16])
}

func (r report) same(other report) bool {
	return r.State == other.State && r.What == other.What && r.Place == other.Place && r.Conversation == other.Conversation && slices.Equal(r.Helpers, other.Helpers)
}

type heldTask struct {
	Ref   string `json:"ref"`
	Title string `json:"title"`
}

type answered struct {
	Mine  bool       `json:"mine"`
	Held  []heldTask `json:"held"`
	Notes []note     `json:"notes,omitempty"`
	Every int        `json:"every,omitempty"`
	Owed  string     `json:"owed,omitempty"`
	Say   string     `json:"say,omitempty"`
	Hold  bool       `json:"hold,omitempty"`
}

type refusedReport struct{ code int }

func (r refusedReport) Error() string {
	return "the server does not take reports: " + strconv.Itoa(r.code)
}

type turn struct {
	session string
	at      int64
	heard   time.Time
	state   string
	what    string
	place   string
	tool    bool
	called  bool
}

func (t *turn) rank() int { return slices.Index([]string{idle, working, waiting}, t.state) }

// after tells the order of two turns also where the clock of the computer is too coarse to.
func (t *turn) after(other *turn) bool {
	return t.heard.After(other.heard) || t.heard.Equal(other.heard) && t.at > other.at
}

type stopping struct {
	happening happening
	asked     context.Context
	answer    chan answered
}

type activity struct {
	send    func(context.Context, report) (answered, error)
	push    func([]note)
	hears   bool
	reminds bool
	rests   time.Duration
	step    time.Duration
	stops   chan stopping
	wake    chan struct{}

	mu      sync.Mutex
	turns   map[string]*turn
	helpers []helper
	notes   []note
	handed  []string
	holds   time.Time
	passing []string
	every   time.Duration
	waiter  int
	waits   int
	owed    []*debt
	worked  int64
	changed chan struct{}
}

func newActivity(send func(context.Context, report) (answered, error)) *activity {
	return &activity{send: send, stops: make(chan stopping), wake: make(chan struct{}, 1), rests: thinkLimit, step: holdLimit, turns: map[string]*turn{}, every: beatEvery, changed: make(chan struct{})}
}

func (a *activity) start() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() { a.run(ctx) })
	return func() {
		cancel()
		running.Wait()
	}
}

func (a *activity) take(heard happening) answered {
	if !heard.asks() {
		a.hear(heard)
		if heard.Holds && heard.Helper == "" {
			return a.hold()
		}
		if heard.Takes && heard.Helper == "" && slices.Contains(talkEvents, heard.Event) {
			owed := a.owes(false)
			return answered{Notes: a.hand(), Owed: owed}
		}
		return answered{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), askLimit)
	defer cancel()
	return a.stop(ctx, heard)
}

func (a *activity) forget() {
	a.mu.Lock()
	defer a.mu.Unlock()
	clear(a.turns)
	a.helpers, a.notes, a.handed, a.passing, a.owed = nil, nil, nil, nil, nil
}

func (a *activity) hear(heard happening) {
	a.mu.Lock()
	if heard.Helper != "" {
		a.applyHelper(heard)
	} else {
		a.apply(heard)
	}
	a.stir()
	a.mu.Unlock()
	a.nudge()
}

func (a *activity) apply(heard happening) {
	if heard.Event != "PreToolUse" && heard.Event != "PermissionRequest" {
		a.holds = time.Time{}
	}
	state, what := heard.state()
	held, called := a.turns[heard.Session], heard.Event == callEvent
	if state == "" || held != nil && !held.called && (called || heard.At < held.at) {
		return
	}
	next := &turn{session: heard.Session, at: heard.At, heard: time.Now(), state: state, what: what, place: placeOf(heard.Place), tool: heard.Event == "PreToolUse", called: called}
	if next.place == "" && held != nil {
		next.place = held.place
	}
	a.turns[heard.Session] = next
	if next.tool || called {
		// A step whose calls were held back may have no hook that ends it.
		if held == nil || !held.tool || !a.holds.IsZero() && time.Now().After(a.holds) {
			for _, each := range a.owed {
				each.steps++
			}
		}
		if next.tool && what != "thegram" && what != "read" && what != "question" && what != "approval" {
			a.worked = heard.At
		}
	}
}

func (a *activity) applyHelper(heard happening) {
	at := slices.IndexFunc(a.helpers, func(each helper) bool { return each.ID == heard.Helper })
	if heard.Event == "SubagentStop" {
		if at >= 0 {
			a.helpers = slices.Concat(a.helpers[:at], a.helpers[at+1:])
		}
		return
	}
	if heard.Event == "SubagentStart" {
		if len(a.turns) == 0 {
			a.turns[heard.Session] = &turn{session: heard.Session, heard: time.Now(), state: working, what: "helper", place: placeOf(heard.Place), tool: true}
		}
		if at < 0 && len(a.helpers) < helpersMost {
			a.helpers = append(slices.Clone(a.helpers), helper{ID: heard.Helper, Name: shown(heard.Kind), State: working})
		}
		return
	}
	if state, what := heard.state(); at >= 0 && state != "" && state != idle {
		a.helpers = slices.Clone(a.helpers)
		a.helpers[at].State, a.helpers[at].What = state, what
	}
}

func (a *activity) current() (report, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var first *turn
	for _, each := range a.turns {
		limit := a.rests
		if each.tool || len(a.helpers) > 0 {
			limit = toolLimit
		}
		if each.called {
			limit = followRest
		}
		if each.state == working && time.Since(each.heard) > limit {
			each.state, each.what, a.helpers = idle, "", nil
		}
		if first == nil || each.rank() > first.rank() || each.rank() == first.rank() && each.after(first) {
			first = each
		}
	}
	for session, each := range a.turns {
		if each != first && each.state == idle && time.Since(each.heard) > turnKept {
			delete(a.turns, session)
		}
	}
	if first == nil {
		return report{}, false
	}
	return report{State: first.state, What: first.what, Place: first.place, Helpers: a.helpers, Conversation: conversationOf(first.session)}, true
}

func (a *activity) run(ctx context.Context) {
	beat := time.NewTimer(beatEvery)
	defer beat.Stop()
	var last report
	var sentAt, pausedUntil time.Time
	var later <-chan time.Time
	reminded := map[string]time.Time{}
	tell := func(told report) []heldTask {
		if time.Now().Before(pausedUntil) {
			return nil
		}
		told.Hears, told.Heard, told.Reminds = a.hears, a.unheard(), a.hears && a.reminds
		said, err := a.send(ctx, told)
		sentAt, last = time.Now(), told
		defer func() { beat.Reset(a.next()) }()
		if err == nil {
			a.absorb(said, told.Heard)
		} else if _, is := err.(refusedReport); is {
			pausedUntil = time.Now().Add(refusedPause)
		}
		return said.Held
	}
	pass := func(told report) {
		tell(told)
		if a.push == nil {
			return
		}
		if notes := a.hand(); len(notes) > 0 {
			a.push(notes)
		}
	}
	settled := func(told report) bool { return told.same(last) && len(a.unheard()) == 0 }
	for {
		select {
		case <-ctx.Done():
			return
		case stop := <-a.stops:
			told, started := a.current()
			if !started {
				told.State = working
			}
			held := slices.DeleteFunc(tell(told), func(each heldTask) bool {
				return len(told.Helpers) > 0 || time.Since(reminded[each.Ref]) < remindGap
			})
			for _, each := range held {
				reminded[each.Ref] = time.Now()
			}
			said := answered{Held: held}
			if stop.happening.Takes && stop.asked.Err() == nil {
				// With subagents at work the turn is over, the work is not.
				said.Owed = a.owes(len(told.Helpers) == 0)
				said.Notes = a.hand()
			}
			if stopText(said) == "" {
				a.hear(stop.happening)
			}
			stop.answer <- said
		case <-beat.C:
			beat.Reset(a.next())
			if told, started := a.current(); started {
				pass(told)
			}
		case <-a.wake:
			told, started := a.current()
			if !started || settled(told) {
				beat.Reset(max(0, time.Until(sentAt.Add(a.next()))))
				continue
			}
			if wait := reportGap - time.Since(sentAt); told.State == last.State && wait > 0 {
				if later == nil {
					later = time.After(wait)
				}
				continue
			}
			pass(told)
		case <-later:
			later = nil
			if told, started := a.current(); started && !settled(told) {
				pass(told)
			}
		}
	}
}

func (a *activity) stop(ctx context.Context, heard happening) answered {
	asked := stopping{heard, ctx, make(chan answered, 1)}
	select {
	case a.stops <- asked:
	case <-ctx.Done():
		a.hear(heard)
		return answered{}
	}
	select {
	case said := <-asked.answer:
		return said
	case <-ctx.Done():
		return answered{}
	}
}
