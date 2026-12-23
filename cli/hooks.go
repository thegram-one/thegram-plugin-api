package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

const (
	hookWait          = 3
	stopWait          = 10
	wakeWait          = 4 * 60 * 60
	interruptSince    = "2.1.335"
	batchEvent        = "PostToolBatch"
	extensionFileName = "thegram-cli.ts"
	pluginFileName    = "thegram-cli.js"
)

//go:embed extension.ts
var extensionSource string

//go:embed opencode.js
var opencodeSource string

var (
	sharedEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionRequest", "SubagentStart", "SubagentStop", "Stop"}
	plainPath    = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
)

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Async   bool   `json:"async,omitempty"`
	Wakes   bool   `json:"asyncRewake,omitempty"`
	Timeout int    `json:"timeout"`
}

type hookGroup struct {
	Hooks []hookHandler `json:"hooks"`
}

func (h home) hookCommand() string { return hookProgram(h.program()) + " hook" }

func (h home) wakeCommand() string { return h.hookCommand() + " " + waitArgument }

func (h home) holdCommand() string { return h.hookCommand() + " " + holdArgument }

// steering is what an agent lets a hook do besides telling: hold a call back before it runs, and wake the agent at rest.
type steering struct{ holds, wakes bool }

func (h home) hookFor(event string, may steering) hookGroup {
	waits := event == "SessionStart" || event == "Stop" || event == batchEvent
	handler := hookHandler{Type: "command", Command: h.hookCommand(), Async: !waits, Timeout: hookWait}
	switch {
	case event == "Stop":
		handler.Timeout = stopWait
		if may.wakes {
			return hookGroup{[]hookHandler{handler, {Type: "command", Command: h.wakeCommand(), Wakes: true, Timeout: wakeWait}}}
		}
	case event == "PreToolUse" && may.holds:
		handler.Command, handler.Async = h.holdCommand(), false
	}
	return hookGroup{[]hookHandler{handler}}
}

func (h home) ownsHook(element *hujson.Value) bool {
	plain := element.Clone()
	plain.Standardize()
	var held hookGroup
	own := []string{h.hookCommand(), h.wakeCommand(), h.holdCommand()}
	return json.Unmarshal(plain.Pack(), &held) == nil && len(held.Hooks) > 0 &&
		!slices.ContainsFunc(held.Hooks, func(each hookHandler) bool { return !slices.Contains(own, each.Command) })
}

func (h home) putHooks(path string, events []string, may steering) error {
	if strings.ContainsAny(hookProgram(h.program()), unsafeInHooks) {
		return fmt.Errorf("hooks cannot run a program in %s: its name has one of %s", h.dir, unsafeInHooks)
	}
	return editJSON(path, func(document *hujson.Value, indent string) error {
		h.takeHooks(document, events)
		for _, event := range events {
			held := document.Find(pointer([]string{"hooks", event}))
			if held == nil {
				if err := putMember(document, indent, 1, []hookGroup{h.hookFor(event, may)}, "hooks", event); err != nil {
					return err
				}
				continue
			}
			list, ok := held.Value.(*hujson.Array)
			if !ok {
				return fmt.Errorf("hooks.%s is not a list", event)
			}
			raw, err := json.MarshalIndent(h.hookFor(event, may), strings.Repeat(indent, 3), indent)
			if err != nil {
				return err
			}
			group, err := hujson.Parse(raw)
			if err != nil {
				return err
			}
			if at := slices.IndexFunc(list.Elements, func(each hujson.Value) bool { return h.ownsHook(&each) }); at >= 0 {
				list.Elements[at].Value = group.Value
				continue
			}
			group.BeforeExtra = hujson.Extra("\n" + strings.Repeat(indent, 3))
			if last := len(list.Elements) - 1; last < 0 {
				list.AfterExtra = hujson.Extra("\n" + strings.Repeat(indent, 2))
			} else if list.Elements[last].AfterExtra != nil {
				group.AfterExtra = hujson.Extra{}
			}
			list.Elements = append(list.Elements, group)
		}
		return nil
	})
}

func (h home) takeHooks(document *hujson.Value, kept []string) {
	hooks := document.Find("/hooks")
	if hooks == nil {
		return
	}
	object, ok := hooks.Value.(*hujson.Object)
	if !ok {
		return
	}
	taken := false
	for at := len(object.Members) - 1; at >= 0; at-- {
		name, named := object.Members[at].Name.Value.(hujson.Literal)
		list, listed := object.Members[at].Value.Value.(*hujson.Array)
		if !named || !listed || slices.Contains(kept, name.String()) {
			continue
		}
		before := len(list.Elements)
		list.Elements = slices.DeleteFunc(list.Elements, func(each hujson.Value) bool { return h.ownsHook(&each) })
		if len(list.Elements) == before {
			continue
		}
		taken = true
		if len(list.Elements) == 0 {
			dropAt(object, at)
		}
	}
	if root := document.Value.(*hujson.Object); taken && len(object.Members) == 0 {
		dropAt(root, memberAt(root, "hooks"))
	}
}

func (h home) dropHooks(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Contains(raw, bytes.Trim(quoted(h.hookCommand()), `"`)) {
		return nil
	}
	if err != nil {
		return err
	}
	return editJSON(path, func(document *hujson.Value, _ string) error {
		h.takeHooks(document, nil)
		return nil
	})
}

func (h home) putSource(path, source string) error {
	filled := strings.NewReplacer(`"__THEGRAM_PROGRAM__"`, string(quoted(h.program())), `"__THEGRAM_SOCKETS__"`, string(quoted(h.sockets()))).Replace(source)
	return writeFile(path, []byte(filled), 0o600)
}

func (h home) renewHooks() {
	unlock, err := h.lockUpdates()
	if err != nil {
		return
	}
	defer unlock()
	held, err := h.readSettings()
	if err != nil || !held.Hooks || held.HookedBy == release {
		return
	}
	for _, each := range agents {
		if each.hook == nil || !reach(each.command) {
			continue
		}
		if state, err := each.state(h); err == nil && state == linked {
			_ = each.hook(h)
		}
	}
	held.HookedBy = release
	_ = writeJSON(h.settings(), held)
}

func dropFile(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func claudeSettings() string { return inHome("CLAUDE_CONFIG_DIR", ".claude", "settings.json") }

func claudeHook(h home) error {
	said, err := run("", "claude", "--version")
	if err != nil {
		return err
	}
	events := append(slices.Clone(sharedEvents), "StopFailure")
	if compareVersions(said, interruptSince) < 0 {
		return h.putHooks(claudeSettings(), append(events, "PostToolUseFailure"), steering{})
	}
	// One hook after all calls of a step, before Claude goes on: what it brings is heard at once, not a step later.
	events = slices.DeleteFunc(events, func(event string) bool { return event == "PostToolUse" })
	return h.putHooks(claudeSettings(), append(events, batchEvent, "Interrupt"), steering{holds: true, wakes: true})
}

func claudeUnhook(h home) error { return h.dropHooks(claudeSettings()) }

func ownChore(dir string) bool {
	dir, memories := filepath.Clean(dir), inHome("CODEX_HOME", ".codex", "memories")
	return dir == memories || strings.HasPrefix(dir, memories+string(filepath.Separator))
}

func codexHooks() string { return inHome("CODEX_HOME", ".codex", "hooks.json") }

func codexHook(h home) error {
	return h.putHooks(codexHooks(), append(slices.Clone(sharedEvents), "Interrupt"), steering{holds: true})
}

func codexUnhook(h home) error { return h.dropHooks(codexHooks()) }

func ompExtension() string {
	return filepath.Join(inHome("PI_CODING_AGENT_DIR", ".omp", "agent", "extensions"), extensionFileName)
}

func ompHook(h home) error {
	if err := ompEntry(h); err != nil {
		return err
	}
	return h.putSource(ompExtension(), strings.Replace(extensionSource, `"__THEGRAM_AGENT__"`, `"omp"`, 1))
}

func ompUnhook(home) error { return dropFile(ompExtension()) }

func piExtension() string {
	return filepath.Join(inHome("PI_CODING_AGENT_DIR", ".pi", "agent", "extensions"), extensionFileName)
}

func piHook(h home) error {
	return h.putSource(piExtension(), strings.Replace(extensionSource, `"__THEGRAM_AGENT__"`, `"pi"`, 1))
}

func piUnhook(home) error { return dropFile(piExtension()) }

func opencodePlugin() string {
	return filepath.Join(filepath.Dir(opencodePath()), "plugins", pluginFileName)
}

func opencodeHook(h home) error { return h.putSource(opencodePlugin(), opencodeSource) }

func opencodeUnhook(home) error { return dropFile(opencodePlugin()) }
