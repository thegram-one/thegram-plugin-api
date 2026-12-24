package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tailscale/hujson"
	"go.yaml.in/yaml/v3"
)

type link int

const (
	unlinked link = iota
	linked
	linkedByKey
	linkedByOAuth
)

const (
	serverName   = "thegram"
	commandLimit = 90 * time.Second
	remoteLimit  = 5 * time.Second
	keyPlugin    = "thegram-api@thegram-api"
	oauthPlugin  = "thegram-cloud@"
)

type agent struct {
	id         string
	name       string
	host       string
	command    string
	state      func(h home) (link, error)
	connect    func(h home) error
	disconnect func(h home) error
	hook       func(h home) error
	unhook     func(h home) error
}

var agents = []agent{
	{"claude", "Claude Code", "claude", "claude", claudeState, claudeConnect, claudeDisconnect, claudeHook, claudeUnhook},
	{"codex", "Codex", "codex", "codex", codexState, codexConnect, codexDisconnect, codexHook, codexUnhook},
	{"omp", "OMP", "omp", "omp", ompState, ompConnect, ompDisconnect, ompHook, ompUnhook},
	{"opencode", "OpenCode", "other", "opencode", opencodeState, opencodeConnect, opencodeDisconnect, opencodeHook, opencodeUnhook},
	{"pi", "Pi", "other", "pi", piState, piConnect, piDisconnect, piHook, piUnhook},
	{"hermes", "Hermes", "other", "hermes", hermesState, hermesConnect, hermesDisconnect, hermesHook, hermesUnhook},
	{"grok", "Grok Build", "other", "grok", grokState, grokConnect, grokDisconnect, grokHook, grokUnhook},
	{"cursor", "Cursor", "other", "cursor-agent", cursorState, cursorConnect, cursorDisconnect, cursorHook, cursorUnhook},
	{"muse", "Muse Code", "other", "muse", museState, museConnect, museDisconnect, museHook, museUnhook},
}

func hooked(id string) bool {
	return id == "claude" || id == "codex" || id == "opencode" || dialects[id] != nil
}

func watchesItself(agent string) bool { return agent == "omp" || agent == "pi" }

type found struct {
	agent
	link link
	err  error
}

func findAgents(h home) (present []found, absent []agent) {
	for _, each := range agents {
		if !reach(each.command) {
			absent = append(absent, each)
			continue
		}
		state, err := each.state(h)
		present = append(present, found{each, state, err})
	}
	return present, absent
}

var inApps = map[string][]string{
	"claude": {
		"~/Library/Application Support/Claude/claude-code/*/*/claude.app/Contents/MacOS/claude",
		"~/Library/Application Support/Claude/claude-code/*/claude.app/Contents/MacOS/claude",
		"~/AppData/Roaming/Claude/claude-code/*/claude.exe",
	},
	"codex": {
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"~/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"/Applications/Codex.app/Contents/Resources/codex",
		"~/Applications/Codex.app/Contents/Resources/codex",
		"~/AppData/Local/OpenAI/Codex/bin/codex.exe",
		"~/AppData/Local/OpenAI/Codex/bin/*/codex.exe",
	},
	"cursor-agent": {
		"/Applications/Cursor.app/Contents/Resources/app/bin/cursor",
		"~/Applications/Cursor.app/Contents/Resources/app/bin/cursor",
		"~/AppData/Local/Programs/cursor/resources/app/bin/cursor.cmd",
	},
}

func reach(command string) bool {
	if _, err := exec.LookPath(command); err == nil {
		return true
	}
	user, _ := os.UserHomeDir()
	for _, pattern := range inApps[command] {
		if rest, own := strings.CutPrefix(pattern, "~/"); own {
			pattern = filepath.Join(user, rest)
		}
		held, _ := filepath.Glob(pattern)
		slices.SortFunc(held, func(one, other string) int { return changed(other).Compare(changed(one)) })
		for _, program := range held {
			if _, err := exec.LookPath(program); err == nil {
				return os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(program)) == nil
			}
		}
	}
	return false
}

func changed(path string) time.Time {
	held, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return held.ModTime()
}

type entry struct {
	Command json.RawMessage   `json:"command"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

func (e *entry) link(h home) link {
	switch {
	case e == nil:
		return unlinked
	case bytes.Contains(e.Command, quoted(h.program())):
		return linked
	case slices.ContainsFunc(keysOf(e.Headers), func(name string) bool { return strings.EqualFold(name, "authorization") }):
		return linkedByKey
	case e.URL != "":
		return linkedByOAuth
	}
	return linkedByKey
}

func quoted(text string) []byte {
	raw, _ := json.Marshal(text)
	return raw
}

func keysOf(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func run(input, name string, args ...string) (string, error) {
	return runWithin(commandLimit, input, name, args...)
}

func runWithin(limit time.Duration, input, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	command.Stdin = strings.NewReader(input)
	var out, problem bytes.Buffer
	command.Stdout, command.Stderr = &out, &problem
	if err := command.Run(); err != nil {
		said := strings.TrimSpace(problem.String())
		if said == "" {
			said = strings.TrimSpace(out.String())
		}
		if said == "" {
			said = err.Error()
		}
		return out.String(), fmt.Errorf("%s %s: %s", name, strings.Join(args[:min(2, len(args))], " "), said)
	}
	return out.String(), nil
}

func inHome(override string, parts ...string) string {
	if dir := os.Getenv(override); override != "" && dir != "" {
		return filepath.Join(dir, parts[len(parts)-1])
	}
	user, _ := os.UserHomeDir()
	return filepath.Join(append([]string{user}, parts...)...)
}

type plugin struct {
	ID       string `json:"id"`
	PluginID string `json:"pluginId"`
	Enabled  bool   `json:"enabled"`
}

func pluginLink(plugins []plugin) link {
	state := unlinked
	for _, each := range plugins {
		id := each.ID + each.PluginID
		switch {
		case !each.Enabled:
		case strings.HasPrefix(id, oauthPlugin):
			return linkedByOAuth
		case id == keyPlugin:
			state = linkedByKey
		}
	}
	return state
}

func claudePlugins() ([]plugin, error) {
	said, err := run("", "claude", "plugin", "list", "--json")
	if err != nil {
		return nil, err
	}
	var plugins []plugin
	return plugins, json.Unmarshal([]byte(said), &plugins)
}

func claudeEntry() (*entry, error) {
	path := inHome("CLAUDE_CONFIG_DIR", ".claude.json")
	var held struct {
		Servers map[string]*entry `json:"mcpServers"`
	}
	err := readJSON(path, &held)
	return held.Servers[serverName], err
}

func claudeState(h home) (link, error) {
	plugins, err := claudePlugins()
	if err != nil {
		return unlinked, err
	}
	if state := pluginLink(plugins); state != unlinked {
		return state, nil
	}
	held, err := claudeEntry()
	return held.link(h), err
}

func claudeConnect(h home) error {
	held, err := claudeEntry()
	if err != nil {
		return err
	}
	if held != nil {
		if _, err := run("", "claude", "mcp", "remove", "--scope", "user", serverName); err != nil {
			return err
		}
	}
	if _, err := run("", "claude", append([]string{"mcp", "add", "--scope", "user", serverName, "--"}, h.serverFor("claude")...)...); err != nil {
		return err
	}
	return claudeTidy()
}

func claudeDisconnect(h home) error {
	_, err := run("", "claude", "mcp", "remove", "--scope", "user", serverName)
	return err
}

func codexPlugins() ([]plugin, error) {
	said, err := runWithin(remoteLimit, "", "codex", "plugin", "list", "--json")
	if err != nil {
		said, err = run("", "codex", "plugin", "list", "--json", "-c", "features.remote_plugin=false")
	}
	if err != nil {
		return nil, err
	}
	var held struct {
		Installed []plugin `json:"installed"`
	}
	return held.Installed, json.Unmarshal([]byte(said), &held)
}

func codexState(h home) (link, error) {
	plugins, err := codexPlugins()
	if err != nil {
		return unlinked, err
	}
	if state := pluginLink(plugins); state != unlinked {
		return state, nil
	}
	said, err := run("", "codex", "mcp", "list", "--json")
	if err != nil {
		return unlinked, err
	}
	var servers []struct {
		Name      string `json:"name"`
		Auth      string `json:"auth_status"`
		Transport struct {
			Command string `json:"command"`
			URL     string `json:"url"`
		} `json:"transport"`
	}
	if err := json.Unmarshal([]byte(said), &servers); err != nil {
		return unlinked, err
	}
	for _, each := range servers {
		if each.Name != serverName {
			continue
		}
		switch {
		case each.Transport.Command == h.program():
			return linked, nil
		case each.Transport.URL != "" && each.Auth != "bearer_token":
			return linkedByOAuth, nil
		}
		return linkedByKey, nil
	}
	return unlinked, nil
}

func codexConnect(h home) error {
	if err := codexTidy(); err != nil {
		return err
	}
	_, err := run("", "codex", append([]string{"mcp", "add", serverName, "--"}, h.serverFor("codex")...)...)
	return err
}

func codexDisconnect(h home) error {
	_, err := run("", "codex", "mcp", "remove", serverName)
	return err
}

func ompPath() string { return inHome("PI_CODING_AGENT_DIR", ".omp", "agent", "mcp.json") }

func ompState(h home) (link, error) {
	plugins, err := ompPlugins()
	if err != nil {
		return unlinked, err
	}
	if len(plugins) > 0 {
		return linkedByOAuth, nil
	}
	held, err := entryAt(ompPath(), "mcpServers", serverName)
	return held.link(h), err
}

func ompConnect(h home) error {
	if err := ompTidy(); err != nil {
		return err
	}
	return ompEntry(h)
}

func ompEntry(h home) error {
	command := h.serverFor("omp")
	return editJSON(ompPath(), func(document *hujson.Value, indent string) error {
		return putMember(document, indent, 1, struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env,omitempty"`
		}{"stdio", command[0], command[1:], agentEnvironment}, "mcpServers", serverName)
	})
}

func ompDisconnect(h home) error { return dropMember(ompPath(), "mcpServers", serverName) }

func opencodePath() string {
	dir := inHome("XDG_CONFIG_HOME", ".config", "opencode")
	for _, name := range []string{"opencode.jsonc", "opencode.json"} {
		if path := filepath.Join(dir, name); exists(path) {
			return path
		}
	}
	return filepath.Join(dir, "opencode.json")
}

var opencodeKeys = [][]string{{"mcp", "servers", serverName}, {"mcp", serverName}}

func opencodeState(h home) (link, error) {
	for _, keys := range opencodeKeys {
		if held, err := entryAt(opencodePath(), keys...); err != nil || held != nil {
			return held.link(h), err
		}
	}
	return unlinked, nil
}

func opencodeConnect(h home) error {
	if err := opencodeTidy(); err != nil {
		return err
	}
	_, err := run("", "opencode", append([]string{"mcp", "add", serverName, "--global", "--"}, h.serverFor("opencode")...)...)
	return err
}

func opencodeDisconnect(h home) error {
	for _, keys := range opencodeKeys {
		if err := dropMember(opencodePath(), keys...); err != nil {
			return err
		}
	}
	return nil
}

func piState(h home) (link, error) {
	held, err := entryAt(inHome("PI_CODING_AGENT_DIR", ".pi", "agent", "mcp.json"), "mcpServers", serverName)
	return held.link(h), err
}

func piConnect(h home) error {
	_, err := run("", "pi", append([]string{"mcp", "add", serverName, "--"}, h.serverFor("pi")...)...)
	return err
}

func piDisconnect(h home) error {
	_, err := run("", "pi", "mcp", "remove", serverName)
	return err
}

func hermesState(h home) (link, error) {
	raw, err := os.ReadFile(inHome("HERMES_HOME", ".hermes", "config.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return unlinked, nil
	}
	if err != nil {
		return unlinked, err
	}
	var held struct {
		Servers map[string]*struct {
			Command string            `yaml:"command"`
			URL     string            `yaml:"url"`
			Headers map[string]string `yaml:"headers"`
		} `yaml:"mcp_servers"`
	}
	if err := yaml.Unmarshal(raw, &held); err != nil {
		return unlinked, err
	}
	server := held.Servers[serverName]
	if server == nil {
		return unlinked, nil
	}
	return (&entry{Command: quoted(server.Command), URL: server.URL, Headers: server.Headers}).link(h), nil
}

func hermesConnect(h home) error {
	command := h.serverFor("hermes")
	if _, err := run("y\ny\n", "hermes", append([]string{"mcp", "add", serverName, "--command", command[0], "--args"}, command[1:]...)...); err != nil {
		return err
	}
	state, err := hermesState(h)
	if err == nil && state != linked {
		err = errors.New("hermes mcp add: the server was not saved")
	}
	return err
}

func hermesDisconnect(h home) error {
	_, err := run("y\n", "hermes", "mcp", "remove", serverName)
	return err
}

func entryAt(path string, keys ...string) (*entry, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	document, err := hujson.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	value := document.Find(pointer(keys))
	if value == nil {
		return nil, nil
	}
	plain := value.Clone()
	plain.Standardize()
	var held entry
	if err := json.Unmarshal(plain.Pack(), &held); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &held, nil
}

func pointer(keys []string) string {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var out strings.Builder
	for _, key := range keys {
		out.WriteString("/" + escape.Replace(key))
	}
	return out.String()
}

var indentShape = regexp.MustCompile(`\n([ \t]+)"`)

func editJSON(path string, edit func(document *hujson.Value, indent string) error) error {
	mode := fs.FileMode(0o600)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	} else if held, statErr := os.Stat(path); statErr == nil {
		mode = held.Mode().Perm()
	}
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}\n")
	}
	document, err := hujson.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	indent := "  "
	if held := indentShape.FindSubmatch(raw); held != nil {
		indent = string(held[1])
	}
	if err := edit(&document, indent); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeFile(path, document.Pack(), mode)
}

func memberAt(object *hujson.Object, key string) int {
	return slices.IndexFunc(object.Members, func(member hujson.ObjectMember) bool {
		name, named := member.Name.Value.(hujson.Literal)
		return named && name.String() == key
	})
}

func putMember(into *hujson.Value, indent string, depth int, value any, keys ...string) error {
	object, ok := into.Value.(*hujson.Object)
	if !ok {
		return fmt.Errorf("%s is not inside an object", keys[0])
	}
	at := memberAt(object, keys[0])
	line := hujson.Extra("\n" + strings.Repeat(indent, depth))
	if at < 0 {
		member := hujson.ObjectMember{Name: hujson.Value{BeforeExtra: line, Value: hujson.String(keys[0])}, Value: hujson.Value{BeforeExtra: hujson.Extra(" "), Value: &hujson.Object{}}}
		if last := len(object.Members) - 1; last < 0 {
			object.AfterExtra = append(bytes.TrimRight(object.AfterExtra, " \t\n"), "\n"+strings.Repeat(indent, depth-1)...)
		} else if object.Members[last].Value.AfterExtra != nil {
			member.Value.AfterExtra = hujson.Extra{}
		}
		object.Members = append(object.Members, member)
		at = len(object.Members) - 1
	}
	if len(keys) > 1 {
		return putMember(&object.Members[at].Value, indent, depth+1, value, keys[1:]...)
	}
	raw, err := json.MarshalIndent(value, strings.Repeat(indent, depth), indent)
	if err != nil {
		return err
	}
	inserted, err := hujson.Parse(raw)
	if err != nil {
		return err
	}
	object.Members[at].Value.Value = inserted.Value
	return nil
}

func dropMember(path string, keys ...string) error {
	held, err := entryAt(path, keys...)
	if err != nil || held == nil {
		return err
	}
	return editJSON(path, func(document *hujson.Value, _ string) error {
		object := document.Value.(*hujson.Object)
		for _, key := range keys[:len(keys)-1] {
			object = object.Members[memberAt(object, key)].Value.Value.(*hujson.Object)
		}
		dropAt(object, memberAt(object, keys[len(keys)-1]))
		return nil
	})
}

func dropAt(object *hujson.Object, at int) {
	gone := object.Members[at]
	object.Members = slices.Delete(object.Members, at, at+1)
	if last := at - 1; at == len(object.Members) && at > 0 && gone.Value.AfterExtra != nil && object.Members[last].Value.AfterExtra == nil {
		object.Members[last].Value.AfterExtra = hujson.Extra{}
	}
	if note := bytes.TrimRight(gone.Name.BeforeExtra, " \t\n"); len(note) > 0 {
		after := &object.AfterExtra
		if at < len(object.Members) {
			after = &object.Members[at].Name.BeforeExtra
		}
		*after = append(slices.Clone(note), *after...)
	}
}
