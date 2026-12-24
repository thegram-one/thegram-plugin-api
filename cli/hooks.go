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
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

const (
	hookWait          = 3
	stopWait          = 10
	wakeWait          = 4 * 60 * 60
	interruptSince    = "2.1.335"
	extensionFileName = "thegram-cli.ts"
	pluginFileName    = "thegram-cli.js"
)

//go:embed extension.ts
var extensionSource string

//go:embed opencode.js
var opencodeSource string

var sharedEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionRequest", "SubagentStart", "SubagentStop", "Stop"}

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

func (h home) wakeCommand() string { return h.hookCommand() + " wait" }

func (h home) hookFor(event string, wakes bool) hookGroup {
	waits := event == "SessionStart" || event == "Stop"
	handler := hookHandler{Type: "command", Command: h.hookCommand(), Async: !waits, Timeout: hookWait}
	if event != "Stop" {
		return hookGroup{[]hookHandler{handler}}
	}
	handler.Timeout = stopWait
	if !wakes {
		return hookGroup{[]hookHandler{handler}}
	}
	return hookGroup{[]hookHandler{handler, {Type: "command", Command: h.wakeCommand(), Wakes: true, Timeout: wakeWait}}}
}

func (h home) ownsHook(element *hujson.Value) bool {
	plain := element.Clone()
	plain.Standardize()
	var held hookGroup
	return json.Unmarshal(plain.Pack(), &held) == nil && len(held.Hooks) > 0 &&
		!slices.ContainsFunc(held.Hooks, func(each hookHandler) bool { return each.Command != h.hookCommand() && each.Command != h.wakeCommand() })
}

func (h home) putHooks(path string, events []string, wakes bool) error {
	if strings.ContainsAny(hookProgram(h.program()), unsafeInHooks) {
		return fmt.Errorf("hooks cannot run a program in %s: its name has one of %s", h.dir, unsafeInHooks)
	}
	return editJSON(path, func(document *hujson.Value, indent string) error {
		return h.putHooksIn(document, indent, events, wakes)
	})
}

func (h home) putHooksIn(document *hujson.Value, indent string, events []string, wakes bool) error {
	h.takeHooks(document, events)
	for _, event := range events {
		held := document.Find(pointer([]string{"hooks", event}))
		if held == nil {
			if err := putMember(document, indent, 1, []hookGroup{h.hookFor(event, wakes)}, "hooks", event); err != nil {
				return err
			}
			continue
		}
		list, ok := held.Value.(*hujson.Array)
		if !ok {
			return fmt.Errorf("hooks.%s is not a list", event)
		}
		raw, err := json.MarshalIndent(h.hookFor(event, wakes), strings.Repeat(indent, 3), indent)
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
			list.AfterExtra = endLine(list.AfterExtra, indent, 2)
		} else if list.Elements[last].AfterExtra != nil {
			group.AfterExtra = hujson.Extra{}
		}
		list.Elements = append(list.Elements, group)
	}
	return nil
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
		if !dropElements(list, h.ownsHook) {
			continue
		}
		taken = true
		if len(list.Elements) == 0 && bare(list.AfterExtra) {
			dropAt(object, at)
		}
	}
	if root := document.Value.(*hujson.Object); taken && len(object.Members) == 0 && bare(object.AfterExtra) {
		dropAt(root, memberAt(root, "hooks"))
	}
}

func (h home) dropHooks(path string) error {
	command := h.hookCommand()
	last := []byte(command[max(0, strings.LastIndex(command, programName)):])
	return editWhere(path, func(raw []byte) bool { return bytes.Contains(raw, last) }, func(document *hujson.Value, _ string) error {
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
	events := append(slices.Clone(sharedEvents), "PostToolUseFailure", "StopFailure")
	recent := compareVersions(said, interruptSince) >= 0
	if recent {
		events = append(events, "Interrupt")
	}
	return h.putHooks(claudeSettings(), events, recent)
}

func claudeUnhook(h home) error { return h.dropHooks(claudeSettings()) }

func ownChore(dir string) bool {
	dir, memories := filepath.Clean(dir), inHome("CODEX_HOME", ".codex", "memories")
	return dir == memories || strings.HasPrefix(dir, memories+string(filepath.Separator))
}

func codexHooks() string { return inHome("CODEX_HOME", ".codex", "hooks.json") }

func codexHook(h home) error {
	return h.putHooks(codexHooks(), append(slices.Clone(sharedEvents), "Interrupt"), false)
}

func codexUnhook(h home) error { return h.dropHooks(codexHooks()) }

func extensionOf(agent string) string {
	return filepath.Join(inHome("PI_CODING_AGENT_DIR", "."+agent, "agent", "extensions"), extensionFileName)
}

func (h home) extend(agent string) error {
	return h.putSource(extensionOf(agent), strings.Replace(extensionSource, `"__THEGRAM_AGENT__"`, string(quoted(agent)), 1))
}

func ompHook(h home) error {
	if err := ompEntry(h); err != nil {
		return err
	}
	return h.extend("omp")
}

func ompUnhook(home) error { return dropFile(extensionOf("omp")) }

func piHook(h home) error { return h.extend("pi") }

func piUnhook(home) error { return dropFile(extensionOf("pi")) }

func opencodePlugin() string {
	return filepath.Join(filepath.Dir(opencodePath()), "plugins", pluginFileName)
}

func opencodeHook(h home) error { return h.putSource(opencodePlugin(), opencodeSource) }

func opencodeUnhook(home) error { return dropFile(opencodePlugin()) }
