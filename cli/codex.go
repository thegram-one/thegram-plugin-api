package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	wakeLimit    = 20 * time.Second
	wakeRetry    = time.Minute
	callQuiet    = 30 * time.Second
	codexStep    = time.Second // no hook follows a call that was held back, and the calls beside it come at once
	runsOnce     = "exec"
	toolsAllowed = `default_tools_approval_mode = "approve"`

	accountApp    = "asdk_app_6acc810ccabc8191acd3f457dc498d43"
	accountAppOff = "\n[apps." + accountApp + "]\nenabled = false\n"
	accountMarket = "openai-curated-remote"
)

var (
	onlyLocalPlugins = []string{"-c", "features.remote_plugin=false"}
	inlineApps       = regexp.MustCompile(`(?m)^[ \t]*apps[ \t]*=`)
	codexTable       = regexp.MustCompile(`(?m)^\[mcp_servers\.` + serverName + `\][ \t]*\r?$`)
)

func codexConfig() string { return inHome("CODEX_HOME", ".codex", "config.toml") }

func editCodex(edit func(text string) string) error {
	path := codexConfig()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	text := edit(string(raw))
	if text == string(raw) {
		return nil
	}
	held, err := os.Stat(path)
	if err != nil {
		return err
	}
	return writeFile(path, []byte(text), held.Mode().Perm())
}

// codexSettle lets Codex use Thegram's tools without a question in the middle of its work, and through this connection alone.
func codexSettle() error {
	return editCodex(func(text string) string { return withoutAccountApp(withToolsAllowed(text)) })
}

func withToolsAllowed(text string) string {
	head := codexTable.FindStringIndex(text)
	if head == nil {
		return text
	}
	table, _, _ := strings.Cut(text[head[1]:], "\n[")
	if strings.Contains(table, "default_tools_approval_mode") {
		return text
	}
	return text[:head[1]] + "\n" + toolsAllowed + text[head[1]:]
}

// withoutAccountApp turns off the Thegram app that a ChatGPT account brings to Codex, on this computer only. Work done through it belongs to no session here, so no comment would reach it.
func withoutAccountApp(text string) string {
	top, _, _ := strings.Cut("\n"+text, "\n[")
	if strings.Contains(text, accountApp) || inlineApps.MatchString(top) {
		return text
	}
	return strings.TrimRight(text, "\n") + "\n" + accountAppOff
}

func codexUnsettle() error {
	return editCodex(func(text string) string { return strings.Replace(text, accountAppOff, "", 1) })
}

func bringsAccountApp() bool {
	return exists(filepath.Join(filepath.Dir(codexConfig()), "plugins", "cache", accountMarket, "thegram-cloud"))
}

func codexProgram(process int) string {
	own := programOf(process)
	if strings.HasPrefix(strings.ToLower(filepath.Base(own)), "codex") && exists(own) {
		return own
	}
	return "codex"
}

func codexQueue(process int) func(ctx context.Context, session, text string) error {
	return func(ctx context.Context, session, text string) error {
		ctx, cancel := context.WithTimeout(ctx, wakeLimit)
		defer cancel()
		command := exec.CommandContext(ctx, codexProgram(process), "queue", "--thread", session, "--message", text)
		command.SysProcAttr = apart()
		if out, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("codex queue: %w: %s", err, out)
		}
		return nil
	}
}

func (l *listening) called(session string, once bool) {
	l.mu.Lock()
	l.once = once
	l.mu.Unlock()
	l.hear(happening{At: time.Now().UnixMicro(), Event: callEvent, Session: session, Place: l.place})
}

// inAnswer brings the comments to a conversation whose hooks do not run, in what its call to Thegram is answered. Where they run they bring them after any tool.
func (l *listening) inAnswer(body []byte) []byte {
	l.mu.Lock()
	session := l.serves
	l.mu.Unlock()
	l.activity.mu.Lock()
	held := l.turns[session]
	alone := held != nil && held.called
	l.activity.mu.Unlock()
	if !alone {
		return body
	}
	owed := l.owes(false)
	return l.putIn(answered{Notes: l.hand(), Owed: owed}, body)
}

// carry takes the comments out for one that wakes the conversation, and carried says whether they arrived. The server is told only then.
func (a *activity) carry(session string, may bool) (notes []note, changed <-chan struct{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	held := a.turns[session]
	busy := held != nil && held.state != idle && (!held.called || time.Since(held.heard) < callQuiet)
	if !may || busy {
		return nil, a.changed
	}
	notes, a.notes = a.notes, nil
	for _, each := range notes {
		a.passing = append(a.passing, each.ID)
	}
	return notes, a.changed
}

func (a *activity) carried(notes []note, arrived bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if arrived {
		a.handed = append(a.handed, a.passing...)
		a.lend(notes)
		a.nudge()
	} else {
		a.notes = append(notes, a.notes...)
	}
	a.passing = nil
}

func (l *listening) unread(ctx context.Context) (session string, notes []note) {
	for {
		l.mu.Lock()
		session, once := l.serves, l.once
		l.mu.Unlock()
		notes, changed := l.carry(session, session != "" && !once)
		if len(notes) > 0 {
			return session, notes
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return "", nil
		}
	}
}

func (l *listening) wakeWith(ctx context.Context, queue func(ctx context.Context, session, text string) error) {
	defer l.wait()()
	pause := wakeRetry
	for {
		session, notes := l.unread(ctx)
		if len(notes) == 0 {
			return
		}
		err := queue(ctx, session, talkText(notes))
		l.carried(notes, err == nil)
		if err == nil {
			pause = wakeRetry
			continue
		}
		select {
		case <-time.After(pause):
			pause = min(2*pause, time.Hour)
		case <-ctx.Done():
			return
		}
	}
}
