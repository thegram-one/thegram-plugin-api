package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"golang.org/x/term"
)

type wishes struct {
	agents     []string
	autoUpdate bool
	hooks      bool
}

func terminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func (h home) setup(args []string) error {
	held, err := h.readSettings()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	list := flags.String("agents", "", "agents to connect (comma-separated, all or none); one left out is disconnected")
	more := flags.String("add", "", "agents to connect as well (comma-separated); the others stay as they are")
	auto := flags.String("auto-update", "", "on | off")
	hooks := flags.String("hooks", "", "on | off")
	flags.StringVar(&held.Server, "server", held.Server, "Thegram address")
	flags.StringVar(&held.Updates, "updates", held.Updates, "update server address")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	for name, given := range map[string]string{"--auto-update": *auto, "--hooks": *hooks} {
		if given != "" && given != "on" && given != "off" {
			return errors.New(name + " on | off")
		}
	}
	if *list != "" && *more != "" {
		return errors.New("give either --agents or --add")
	}
	first, asks := !h.installed(), terminal()
	fmt.Println("Looking for coding agents…")
	present, absent := findAgents(h)
	show(present, absent)
	key, err := h.askKey(held.Server, false)
	if err != nil {
		return err
	}
	wanted := wishes{autoUpdate: *auto == "on" || *auto == "" && (first || held.AutoUpdate), hooks: *hooks == "on" || *hooks == "" && (first || asks || held.Hooks)}
	switch {
	case *list != "":
		wanted.agents, err = named(*list, present)
	case *more != "":
		if wanted.agents, err = named(*more, present); err == nil {
			wanted.agents = append(wanted.agents, connected(present)...)
		}
	case asks:
		wanted.agents, err = chooseAgents(present, first)
	case first:
		wanted.agents, err = named("all", present)
	default:
		wanted.agents = connected(present)
	}
	if err != nil {
		return err
	}
	if *hooks == "" && asks {
		if err := chooseHooks(&wanted.hooks); err != nil {
			return err
		}
	}
	if *auto == "" && asks {
		if err := chooseUpdates(&wanted.autoUpdate); err != nil {
			return err
		}
	}
	held.AutoUpdate, held.Hooks, held.HookedBy = wanted.autoUpdate, wanted.hooks, release
	if err := h.place(); err != nil {
		return err
	}
	if err := errors.Join(h.writeKey(key), writeJSON(h.settings(), held)); err != nil {
		return err
	}
	return h.apply(present, wanted)
}

func show(present []found, absent []agent) {
	for _, each := range present {
		fmt.Printf("  %-12s %s\n", each.name, each.describe())
	}
	if len(absent) > 0 {
		names := make([]string, len(absent))
		for at, each := range absent {
			names[at] = each.name
		}
		fmt.Printf("  Not installed: %s\n", strings.Join(names, ", "))
	}
	fmt.Println()
}

func (f found) describe() string {
	switch {
	case f.err != nil:
		return "its settings could not be read: " + f.err.Error()
	case f.link == linked:
		return "connected"
	case f.link == linkedByKey:
		return "connected with an API key the earlier way"
	case f.link == linkedByOAuth:
		return "connected by sign-in (OAuth)"
	}
	return "not connected"
}

func named(list string, present []found) ([]string, error) {
	var ids []string
	switch list {
	case "none":
		return ids, nil
	case "all":
		for _, each := range present {
			if each.err == nil && each.link != linkedByOAuth {
				ids = append(ids, each.id)
			}
		}
		return ids, nil
	}
	for id := range strings.SplitSeq(list, ",") {
		id = strings.TrimSpace(id)
		at := slices.IndexFunc(present, func(each found) bool { return each.id == id })
		switch {
		case at < 0:
			return nil, fmt.Errorf("%s: not found on this computer", id)
		case present[at].err != nil:
			return nil, fmt.Errorf("%s: %s", id, present[at].describe())
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func connected(present []found) []string {
	var ids []string
	for _, each := range present {
		if each.link == linked {
			ids = append(ids, each.id)
		}
	}
	return ids
}

func chooseAgents(present []found, first bool) ([]string, error) {
	var options []huh.Option[string]
	for _, each := range present {
		label, chosen := each.name, first || each.link != unlinked
		if each.link == linkedByOAuth {
			label, chosen = label+" (choosing it replaces the sign-in connection)", false
		}
		if each.err == nil {
			options = append(options, huh.NewOption(label, each.id).Selected(chosen))
		}
	}
	if len(options) == 0 {
		return nil, errors.New("there is no coding agent to connect")
	}
	var chosen []string
	err := huh.NewMultiSelect[string]().
		Title("Where should Thegram be connected?").
		Description("space selects, enter goes on").
		Options(options...).Height(len(options) + 3).Value(&chosen).Run()
	return chosen, err
}

func chooseUpdates(auto *bool) error {
	return huh.NewConfirm().
		Title("Update automatically?").
		Description("Checks for a new version when an agent starts and installs only what Thegram signed.").
		Affirmative("Yes").Negative("No").Value(auto).Run()
}

func chooseHooks(hooks *bool) error {
	return huh.NewConfirm().
		Title("See your agents at work in Thegram?").
		Description("Shows working, waiting or idle with the folder's name, passes an agent the comments on its task as they come, and reminds it of a task it left open. Commands, file contents and conversations are not sent.").
		Affirmative("Yes").Negative("No").Value(hooks).Run()
}

func (h home) askKey(server string, replace bool) (string, error) {
	if key := strings.TrimSpace(os.Getenv("THEGRAM_API_KEY")); key != "" {
		_ = os.Unsetenv("THEGRAM_API_KEY")
		return key, checkKey(server, key)
	}
	if !replace {
		key, err := h.readKey()
		if err != nil {
			return "", err
		}
		if key != "" {
			if err := checkKey(server, key); err == nil {
				return key, nil
			} else if !refused(err) {
				return "", err
			}
			fmt.Println("The saved API key has expired or was revoked.")
		}
	}
	page := strings.TrimSuffix(server, "/") + keysPage
	if !terminal() {
		key, err := keyFromBrowser(server, browse)
		if errors.Is(err, errNoBrowser) {
			err = fmt.Errorf("an API key is needed: the person creates one at %s and stores it as the secret THEGRAM_API_KEY of this environment, then run this again. Do not take the key in the chat", page)
		}
		return key, err
	}
	fmt.Printf("Create an API key here. One key connects every agent.\n  %s\n\n", page)
	browse(page)
	var key string
	err := huh.NewInput().Title("API key").EchoMode(huh.EchoModePassword).Value(&key).
		Validate(func(given string) error { return checkKey(server, strings.TrimSpace(given)) }).Run()
	return strings.TrimSpace(key), err
}

func checkKey(server, key string) error {
	if !keyShape.MatchString(key) {
		return refusal("an API key starts with tgk_; check that all of it was pasted")
	}
	err := greet(server, key)
	if refused(err) {
		return refusal("this API key has expired or was revoked")
	}
	return err
}

func browse(page string) bool { return os.Getenv("SSH_CONNECTION") == "" && openPage(page) }

func (h home) place() error {
	own, err := ownProgram()
	if err != nil {
		return err
	}
	if held, err := filepath.EvalSymlinks(h.program()); err != nil || held != own {
		if err := h.copyProgram(own); err != nil {
			return err
		}
	}
	if shortcut := h.shortcut(); shortcut != "" && !exists(shortcut) && packageRemoval() == "" {
		_ = os.Remove(shortcut)
		return os.Symlink(h.program(), shortcut)
	}
	return nil
}

func (h home) shortcut() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(user, ".local", "bin")
	if !slices.Contains(filepath.SplitList(os.Getenv("PATH")), dir) || !exists(dir) {
		return ""
	}
	return filepath.Join(dir, "thegram")
}

func (h home) apply(present []found, wanted wishes) error {
	var failed []string
	done := 0
	for _, each := range present {
		var err error
		switch chosen := slices.Contains(wanted.agents, each.id); {
		case chosen && each.link != linked:
			err = each.connect(h)
		case !chosen && each.link == linked:
			if err = errors.Join(each.leave(h), each.disconnect(h)); err == nil {
				fmt.Printf("  - %s: disconnected\n", each.name)
				continue
			}
		case !chosen:
			continue
		}
		if err == nil && each.hook != nil {
			if wanted.hooks {
				err = each.hook(h)
			} else {
				err = each.unhook(h)
			}
		}
		if err != nil {
			failed = append(failed, each.name)
			fmt.Printf("  ✗ %s: %v\n", each.name, err)
			continue
		}
		done++
		fmt.Printf("  ✓ %s\n", each.name)
		if each.id == "codex" && wanted.hooks {
			fmt.Println("    Codex uses new hooks after you approve them once: /hooks in Codex")
		}
	}
	fmt.Println()
	if done > 0 {
		fmt.Println("Sessions you start from now on can use Thegram.")
	} else if len(failed) == 0 {
		fmt.Printf("An agent that is not listed connects by adding this MCP server to its own settings.\n  command    %s\n  arguments  mcp \"Agent name\"\n\n", h.program())
	}
	if wanted.autoUpdate {
		fmt.Println("Automatic updates: on")
	} else {
		fmt.Println("Automatic updates: off. Update yourself: " + h.called() + " update")
	}
	fmt.Println(hooksLine(wanted.hooks))
	fmt.Println("Change this later: " + h.called() + " setup")
	if len(failed) > 0 {
		return fmt.Errorf("could not connect: %s", strings.Join(failed, ", "))
	}
	return nil
}

func hooksLine(on bool) string {
	if on {
		return "Agents at work in Thegram: on"
	}
	return "Agents at work in Thegram: off"
}

func (a agent) leave(h home) error {
	if a.unhook == nil {
		return nil
	}
	return a.unhook(h)
}

func (h home) called() string {
	if h.ours(h.shortcut()) || packageRemoval() != "" {
		return "thegram"
	}
	return h.program()
}

func (h home) ours(shortcut string) bool {
	held, err := os.Readlink(shortcut)
	return err == nil && held == h.program()
}

func (h home) replaceKey() error {
	held, err := h.readSettings()
	if err != nil {
		return err
	}
	key, err := h.askKey(held.Server, true)
	if err != nil {
		return err
	}
	if err := h.writeKey(key); err != nil {
		return err
	}
	fmt.Println("The API key was replaced. Running sessions use it at once.")
	return nil
}

func (h home) status() error {
	held, err := h.readSettings()
	if err != nil {
		return err
	}
	var state updateState
	if err := readJSON(h.updates(), &state); err != nil {
		return err
	}
	key, err := h.readKey()
	if err != nil {
		return err
	}
	fmt.Printf("Thegram CLI %s\n", release)
	switch err := greet(held.Server, key); {
	case key == "":
		fmt.Println("API key: none")
	case err == nil:
		fmt.Println("API key: working")
	case refused(err):
		fmt.Printf("API key: expired or revoked. Replace it: %s key\n", h.called())
	default:
		fmt.Println("API key: could not be checked: " + err.Error())
	}
	auto := "off"
	if held.AutoUpdate {
		auto = "on"
	}
	if !state.CheckedAt.IsZero() {
		auto += ", last checked " + state.CheckedAt.Local().Format("2006-01-02 15:04")
	}
	if state.Problem != "" {
		auto += ", failed: " + state.Problem
	}
	fmt.Printf("Automatic updates: %s\n", auto)
	fmt.Print(hooksLine(held.Hooks))
	if !held.Hooks {
		fmt.Print(". Turn it on: " + h.called() + " setup")
	}
	fmt.Print("\n\n")
	present, absent := findAgents(h)
	show(present, absent)
	return nil
}

func (h home) uninstall() error {
	present, _ := findAgents(h)
	var failed []string
	for _, each := range present {
		if each.err == nil && each.link != linked {
			continue
		}
		err := each.err
		if err == nil {
			err = errors.Join(each.leave(h), each.disconnect(h))
		}
		if err != nil {
			failed = append(failed, each.name)
			fmt.Printf("  ✗ %s: %v\n", each.name, err)
			continue
		}
		fmt.Printf("  - %s: disconnected\n", each.name)
	}
	if len(failed) > 0 {
		return fmt.Errorf("the program was kept because these are still connected: %s", strings.Join(failed, ", "))
	}
	if shortcut := h.shortcut(); h.ours(shortcut) {
		_ = os.Remove(shortcut)
	}
	if err := os.RemoveAll(h.sockets()); err != nil {
		return err
	}
	if err := dropProgram(h.program()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, path := range []string{h.key(), h.settings(), h.updates(), h.lock(), filepath.Dir(h.program()), h.dir} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	fmt.Println("Everything was removed. Revoke the API key in Thegram's settings.")
	if removal := packageRemoval(); removal != "" {
		fmt.Println("Remove the package with: " + removal)
	}
	return nil
}
