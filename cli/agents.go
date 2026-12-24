package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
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
	{"hermes", "Hermes", "other", "hermes", hermesState, hermesConnect, hermesDisconnect, nil, nil},
}

func hooked(id string) bool {
	return slices.ContainsFunc(agents, func(each agent) bool { return each.id == id && each.hook != nil })
}

func watchesItself(agent string) bool { return agent == "omp" || agent == "pi" }

type found struct {
	agent
	link link
	err  error
}

func findAgents(h home) (present []found, absent []agent) {
	var here []agent
	for _, each := range agents {
		if reach(each.command) {
			here = append(here, each)
		} else {
			absent = append(absent, each)
		}
	}
	for each := range together(here, func(each agent) found {
		state, err := each.state(h)
		return found{each, state, err}
	}) {
		present = append(present, each)
	}
	return present, absent
}

func together[From, To any](all []From, do func(From) To) iter.Seq[To] {
	done := make([]chan To, len(all))
	for at, each := range all {
		done[at] = make(chan To, 1)
		go func() { done[at] <- do(each) }()
	}
	return func(yield func(To) bool) {
		for _, each := range done {
			if !yield(<-each) {
				return
			}
		}
	}
}

var inApps = map[string][]string{
	"claude": {
		"Library/Application Support/Claude/claude-code/*/*/claude.app/Contents/MacOS/claude",
		"Library/Application Support/Claude/claude-code/*/claude.app/Contents/MacOS/claude",
		"AppData/Roaming/Claude/claude-code/*/claude.exe",
	},
	"codex": {
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"/Applications/Codex.app/Contents/Resources/codex",
		"Applications/Codex.app/Contents/Resources/codex",
		"AppData/Local/OpenAI/Codex/bin/codex.exe",
		"AppData/Local/OpenAI/Codex/bin/*/codex.exe",
	},
}

func reach(command string) bool {
	if _, err := exec.LookPath(command); err == nil {
		return true
	}
	user, _ := os.UserHomeDir()
	for _, pattern := range inApps[command] {
		root := user
		if rest, all := strings.CutPrefix(pattern, "/"); all {
			root, pattern = "/", rest
		}
		for _, program := range newestIn(root, pattern) {
			if _, err := exec.LookPath(program); err == nil {
				return os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(program)) == nil
			}
		}
	}
	return false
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
	case e.runs(h.program()):
		return linked
	case slices.ContainsFunc(keysOf(e.Headers), func(name string) bool { return strings.EqualFold(name, "authorization") }):
		return linkedByKey
	case e.URL != "":
		return linkedByOAuth
	}
	return linkedByKey
}

func (e *entry) runs(program string) bool {
	var word string
	var words []string
	_, _ = json.Unmarshal(e.Command, &word), json.Unmarshal(e.Command, &words)
	return word == program || slices.Contains(words, program)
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
	ctx, cancel := context.WithTimeout(context.Background(), commandLimit)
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

func order(name string, args ...string) error {
	_, err := run("", name, args...)
	return err
}

func read(into any, name string, args ...string) error {
	said, err := run("", name, args...)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(said), into)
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

func (p plugin) name() string { return p.ID + p.PluginID }

func pluginLink(plugins []plugin) link {
	state := unlinked
	for _, each := range plugins {
		switch {
		case !each.Enabled:
		case strings.HasPrefix(each.name(), oauthPlugin):
			return linkedByOAuth
		case each.name() == keyPlugin:
			state = linkedByKey
		}
	}
	return state
}

func claudePlugins() (plugins []plugin, err error) {
	err = read(&plugins, "claude", "plugin", "list", "--json")
	return plugins, err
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
		if err := claudeDisconnect(h); err != nil {
			return err
		}
	}
	if err := order("claude", append([]string{"mcp", "add", "--scope", "user", serverName, "--"}, h.serverFor("claude")...)...); err != nil {
		return err
	}
	return claudeTidy()
}

func claudeDisconnect(home) error {
	return order("claude", "mcp", "remove", "--scope", "user", serverName)
}

func codexPlugins() ([]plugin, error) {
	var held struct {
		Installed []plugin `json:"installed"`
	}
	err := read(&held, "codex", "plugin", "list", "--json")
	return held.Installed, err
}

func codexState(h home) (link, error) {
	plugins, err := codexPlugins()
	if err != nil {
		return unlinked, err
	}
	if state := pluginLink(plugins); state != unlinked {
		return state, nil
	}
	var servers []struct {
		Name      string `json:"name"`
		Auth      string `json:"auth_status"`
		Transport struct {
			Command string `json:"command"`
			URL     string `json:"url"`
		} `json:"transport"`
	}
	if err := read(&servers, "codex", "mcp", "list", "--json"); err != nil {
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
	return order("codex", append([]string{"mcp", "add", serverName, "--"}, h.serverFor("codex")...)...)
}

func codexDisconnect(home) error { return order("codex", "mcp", "remove", serverName) }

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

func ompDisconnect(home) error { return editJSON(ompPath(), takeMember("mcpServers", serverName)) }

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
	return order("opencode", append([]string{"mcp", "add", serverName, "--global", "--"}, h.serverFor("opencode")...)...)
}

func opencodeDisconnect(home) error {
	for _, keys := range opencodeKeys {
		if err := editJSON(opencodePath(), takeMember(keys...)); err != nil {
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
	return order("pi", append([]string{"mcp", "add", serverName, "--"}, h.serverFor("pi")...)...)
}

func piDisconnect(home) error { return order("pi", "mcp", "remove", serverName) }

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

func hermesDisconnect(home) error {
	_, err := run("y\n", "hermes", "mcp", "remove", serverName)
	return err
}

func entryAt(path string, keys ...string) (*entry, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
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

func indentOf(document *hujson.Value) string {
	if object, ok := document.Value.(*hujson.Object); ok && len(object.Members) > 0 {
		before := string(object.Members[0].Name.BeforeExtra)
		if indent := before[strings.LastIndexByte(before, '\n')+1:]; indent != before && indent != "" && strings.Trim(indent, " \t") == "" {
			return indent
		}
	}
	return "  "
}

type change func(document *hujson.Value, indent string) error

func editWhere(path string, concerned func(raw []byte) bool, edit change) error {
	if raw, err := os.ReadFile(path); err == nil && !concerned(raw) {
		return nil
	}
	return editJSON(path, edit)
}

func editJSON(path string, edit change) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		raw, err = []byte("{}\n"), nil
	}
	if err != nil {
		return err
	}
	next, err := edited(raw, edit)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(next, raw) {
		return nil
	}
	mode := fs.FileMode(0o600)
	if held, err := os.Stat(path); err == nil {
		mode = held.Mode().Perm()
	}
	return writeFile(path, next, mode)
}

func edited(raw []byte, edit change) ([]byte, error) {
	document, err := hujson.Parse(bytes.Clone(raw))
	if err != nil {
		return nil, err
	}
	err = edit(&document, indentOf(&document))
	return document.Pack(), err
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
			object.AfterExtra = endLine(object.AfterExtra, indent, depth-1)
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

func takeMember(keys ...string) change {
	return func(document *hujson.Value, _ string) error {
		if document.Find(pointer(keys)) == nil {
			return nil
		}
		object := document.Value.(*hujson.Object)
		for _, key := range keys[:len(keys)-1] {
			object = object.Members[memberAt(object, key)].Value.Value.(*hujson.Object)
		}
		dropAt(object, memberAt(object, keys[len(keys)-1]))
		return nil
	}
}

func dropAt(object *hujson.Object, at int) {
	gone, next := object.Members[at], &object.AfterExtra
	var last *hujson.Value
	if at+1 < len(object.Members) {
		next = &object.Members[at+1].Name.BeforeExtra
	} else if at > 0 {
		last = &object.Members[at-1].Value
	}
	closeGap(gone.Name.BeforeExtra, gone.Value.AfterExtra, last, next)
	object.Members = slices.Delete(object.Members, at, at+1)
}

func dropElements(list *hujson.Array, unwanted func(*hujson.Value) bool) (dropped bool) {
	for at := len(list.Elements) - 1; at >= 0; at-- {
		gone, next := list.Elements[at], &list.AfterExtra
		if !unwanted(&gone) {
			continue
		}
		var last *hujson.Value
		if at+1 < len(list.Elements) {
			next = &list.Elements[at+1].BeforeExtra
		} else if at > 0 {
			last = &list.Elements[at-1]
		}
		closeGap(gone.BeforeExtra, gone.AfterExtra, last, next)
		list.Elements, dropped = slices.Delete(list.Elements, at, at+1), true
	}
	return dropped
}

const blank = " \t\r\n"

func closeGap(note, comma hujson.Extra, last *hujson.Value, next *hujson.Extra) {
	var left hujson.Extra
	if last != nil && comma == nil {
		left, last.AfterExtra = slices.Clone(last.AfterExtra), nil
	} else if last != nil && last.AfterExtra == nil {
		last.AfterExtra = hujson.Extra{}
	}
	for _, each := range []hujson.Extra{note, comma} {
		if each = bytes.TrimRight(each, blank); len(each) > 0 {
			left = append(append(left, each...), '\n')
		}
	}
	if bytes.HasPrefix(bytes.TrimLeft(*next, " \t\r"), []byte("\n")) {
		left = bytes.TrimSuffix(left, []byte("\n"))
	}
	*next = append(left, *next...)
}

func bare(extra hujson.Extra) bool { return len(bytes.Trim(extra, blank)) == 0 }

func endLine(extra hujson.Extra, indent string, depth int) hujson.Extra {
	return append(bytes.TrimRight(extra, blank), "\n"+strings.Repeat(indent, depth)...)
}
