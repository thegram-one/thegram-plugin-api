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
	extensionFileName = "thegram-cli.ts"
	pluginFileName    = "thegram-cli.js"
	hermesManifest    = "name: thegram\nversion: 1.0.0\ndescription: Tells Hermes how work is done with Thegram. Written by thegram setup.\nauthor: Thegram\nprovides_hooks: [pre_llm_call]\n"
)

//go:embed extension.ts
var extensionSource string

//go:embed opencode.js
var opencodeSource string

//go:embed hermes.py
var hermesSource string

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
	var held struct {
		hookGroup
		Command string `json:"command"`
	}
	ours := func(command string) bool {
		return command == h.hookCommand() || strings.HasPrefix(command, h.hookCommand()+" ")
	}
	return json.Unmarshal(plain.Pack(), &held) == nil && (ours(held.Command) || len(held.Hooks) > 0) &&
		!slices.ContainsFunc(held.Hooks, func(each hookHandler) bool { return !ours(each.Command) })
}

func (h home) putHooks(path string, events []string, wakes bool) error {
	return h.putEach(path, events, func(event string) any { return h.hookFor(event, wakes) })
}

func (h home) putEach(path string, events []string, hookFor func(event string) any) error {
	if strings.ContainsAny(hookProgram(h.program()), unsafeInHooks) {
		return fmt.Errorf("hooks cannot run a program in %s: its name has one of %s", h.dir, unsafeInHooks)
	}
	return editJSON(path, func(document *hujson.Value, indent string) error {
		h.takeHooks(document, events)
		for _, event := range events {
			held := document.Find(pointer([]string{"hooks", event}))
			if held == nil {
				if err := putMember(document, indent, 1, []any{hookFor(event)}, "hooks", event); err != nil {
					return err
				}
				continue
			}
			list, ok := held.Value.(*hujson.Array)
			if !ok {
				return fmt.Errorf("hooks.%s is not a list", event)
			}
			raw, err := json.MarshalIndent(hookFor(event), strings.Repeat(indent, 3), indent)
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
	filled := strings.NewReplacer(`"__THEGRAM_PROGRAM__"`, string(quoted(h.program())), `"__THEGRAM_SOCKETS__"`, string(quoted(h.sockets())), `"__THEGRAM_GUIDANCE__"`, string(quoted(guidance))).Replace(source)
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

func hermesPlugin() string {
	return filepath.Join(filepath.Dir(inHome("HERMES_HOME", ".hermes", "config.yaml")), "plugins", serverName)
}

func hermesHook(h home) error {
	if err := h.putSource(filepath.Join(hermesPlugin(), "__init__.py"), hermesSource); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(hermesPlugin(), "plugin.yaml"), []byte(hermesManifest), 0o600); err != nil {
		return err
	}
	_, err := run("", "hermes", "plugins", "enable", serverName)
	return err
}

func hermesUnhook(home) error {
	if !exists(hermesPlugin()) {
		return nil
	}
	_, err := run("y\n", "hermes", "plugins", "remove", serverName)
	return err
}
