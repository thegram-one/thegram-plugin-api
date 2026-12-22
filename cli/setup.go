package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	list := flags.String("agents", "", say("연결할 에이전트 (쉼표로 구분, all, none)", "agents to connect (comma-separated, all or none)"))
	auto := flags.String("auto-update", "", "on | off")
	flags.StringVar(&held.Server, "server", held.Server, say("Thegram 주소", "Thegram address"))
	flags.StringVar(&held.Updates, "updates", held.Updates, say("업데이트 서버 주소", "update server address"))
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if *auto != "" && *auto != "on" && *auto != "off" {
		return errors.New("--auto-update on | off")
	}
	if !terminal() && (*list == "" || *auto == "") {
		return errors.New(say("터미널이 아니면 --agents와 --auto-update를 함께 주세요", "without a terminal, give both --agents and --auto-update"))
	}
	first := !h.installed()
	fmt.Println(say("코딩 에이전트를 찾고 있어요…", "Looking for coding agents…"))
	present, absent := findAgents(h)
	show(present, absent)
	key, err := h.askKey(held.Server, false)
	if err != nil {
		return err
	}
	wanted := wishes{autoUpdate: *auto == "on" || *auto == "" && (first || held.AutoUpdate)}
	if *list != "" {
		if wanted.agents, err = named(*list, present); err != nil {
			return err
		}
	} else if wanted.agents, err = chooseAgents(present, first); err != nil {
		return err
	}
	if *auto == "" {
		if err := chooseUpdates(&wanted.autoUpdate); err != nil {
			return err
		}
	}
	held.AutoUpdate = wanted.autoUpdate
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
		fmt.Printf("  %s: %s\n", say("설치되지 않음", "Not installed"), strings.Join(names, ", "))
	}
	fmt.Println()
}

func (f found) describe() string {
	switch {
	case f.err != nil:
		return say("설정을 읽지 못했어요: ", "its settings could not be read: ") + f.err.Error()
	case f.link == linked:
		return say("연결됨", "connected")
	case f.link == linkedByKey:
		return say("예전 방식의 API 키로 연결됨", "connected with an API key the earlier way")
	case f.link == linkedByOAuth:
		return say("로그인(OAuth)으로 연결됨. 그대로 둬요", "connected by sign-in (OAuth); left as it is")
	}
	return say("연결 안 됨", "not connected")
}

func (f found) offered() bool { return f.err == nil && f.link != linkedByOAuth }

func named(list string, present []found) ([]string, error) {
	var ids []string
	switch list {
	case "none":
		return ids, nil
	case "all":
		for _, each := range present {
			if each.offered() {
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
			return nil, fmt.Errorf("%s: %s", id, say("이 컴퓨터에서 찾지 못했어요", "not found on this computer"))
		case !present[at].offered():
			return nil, fmt.Errorf("%s: %s", id, present[at].describe())
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func chooseAgents(present []found, first bool) ([]string, error) {
	var options []huh.Option[string]
	for _, each := range present {
		if each.offered() {
			options = append(options, huh.NewOption(each.name, each.id).Selected(first || each.link != unlinked))
		}
	}
	if len(options) == 0 {
		return nil, errors.New(say("연결할 수 있는 코딩 에이전트가 없어요", "there is no coding agent to connect"))
	}
	var chosen []string
	err := huh.NewMultiSelect[string]().
		Title(say("어디에 연결할까요?", "Where should Thegram be connected?")).
		Description(say("스페이스로 고르고 엔터로 넘어가요", "space selects, enter goes on")).
		Options(options...).Height(len(options) + 3).Value(&chosen).Run()
	return chosen, err
}

func chooseUpdates(auto *bool) error {
	return huh.NewConfirm().
		Title(say("자동으로 업데이트할까요?", "Update automatically?")).
		Description(say("에이전트를 시작할 때 새 버전을 확인하고, Thegram이 서명한 것만 설치해요.", "Checks for a new version when an agent starts and installs only what Thegram signed.")).
		Affirmative(say("네", "Yes")).Negative(say("아니요", "No")).Value(auto).Run()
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
			fmt.Println(say("저장된 API 키가 만료됐거나 취소됐어요.", "The saved API key has expired or was revoked."))
		}
	}
	if !terminal() {
		return "", errors.New(say("THEGRAM_API_KEY 환경 변수에 API 키를 넣어 주세요", "put the API key in the THEGRAM_API_KEY environment variable"))
	}
	page := strings.TrimSuffix(server, "/") + keysPage
	fmt.Printf("%s\n  %s\n\n", say("여기에서 API 키를 만들어 주세요. 한 개로 모든 에이전트가 연결돼요.", "Create an API key here. One key connects every agent."), page)
	browse(page)
	var key string
	err := huh.NewInput().Title(say("API 키", "API key")).EchoMode(huh.EchoModePassword).Value(&key).
		Validate(func(given string) error { return checkKey(server, strings.TrimSpace(given)) }).Run()
	return strings.TrimSpace(key), err
}

func checkKey(server, key string) error {
	if !keyShape.MatchString(key) {
		return refusal(say("API 키는 tgk_로 시작해요. 전체를 붙여 넣었는지 확인해 주세요", "an API key starts with tgk_; check that all of it was pasted"))
	}
	err := greet(server, key)
	if refused(err) {
		return refusal(say("만료됐거나 취소된 API 키예요", "this API key has expired or was revoked"))
	}
	return err
}

func browse(page string) {
	if os.Getenv("SSH_CONNECTION") != "" {
		return
	}
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", page).Start()
	case "linux":
		if os.Getenv("DISPLAY")+os.Getenv("WAYLAND_DISPLAY") != "" {
			_ = exec.Command("xdg-open", page).Start()
		}
	}
}

func (h home) place() error {
	own, err := os.Executable()
	if err != nil {
		return err
	}
	if own, err = filepath.EvalSymlinks(own); err != nil {
		return err
	}
	if held, err := filepath.EvalSymlinks(h.program()); err != nil || held != own {
		source, err := os.Open(own)
		if err != nil {
			return err
		}
		defer source.Close()
		raw, err := io.ReadAll(source)
		if err != nil {
			return err
		}
		if err := writeFile(h.program(), raw, 0o755); err != nil {
			return err
		}
	}
	if shortcut := h.shortcut(); shortcut != "" && !exists(shortcut) {
		_ = os.Remove(shortcut)
		return os.Symlink(h.program(), shortcut)
	}
	return nil
}

func (h home) shortcut() string {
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
			if err = each.disconnect(h); err == nil {
				fmt.Printf("  - %s: %s\n", each.name, say("연결을 풀었어요", "disconnected"))
				continue
			}
		case !chosen:
			continue
		}
		if err != nil {
			failed = append(failed, each.name)
			fmt.Printf("  ✗ %s: %v\n", each.name, err)
			continue
		}
		done++
		fmt.Printf("  ✓ %s\n", each.name)
	}
	fmt.Println()
	if done > 0 {
		fmt.Println(say("새로 시작하는 세션부터 Thegram을 쓸 수 있어요.", "Sessions you start from now on can use Thegram."))
	}
	if wanted.autoUpdate {
		fmt.Println(say("자동 업데이트: 켜짐", "Automatic updates: on"))
	} else {
		fmt.Println(say("자동 업데이트: 꺼짐 (thegram update로 직접 업데이트해요)", "Automatic updates: off (run thegram update yourself)"))
	}
	fmt.Println(say("선택 바꾸기: ", "Change this later: ") + h.called() + " setup")
	if len(failed) > 0 {
		return fmt.Errorf("%s: %s", say("연결하지 못했어요", "could not connect"), strings.Join(failed, ", "))
	}
	return nil
}

func (h home) called() string {
	if h.ours(h.shortcut()) {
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
	fmt.Println(say("API 키를 바꿨어요. 켜져 있는 세션에도 바로 적용돼요.", "The API key was replaced. Running sessions use it at once."))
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
		fmt.Println(say("API 키: 없음", "API key: none"))
	case err == nil:
		fmt.Println(say("API 키: 사용 중", "API key: working"))
	case refused(err):
		fmt.Printf("%s %s key\n", say("API 키: 만료됐거나 취소됨. 바꾸기:", "API key: expired or revoked. Replace it:"), h.called())
	default:
		fmt.Println(say("API 키: 확인하지 못함: ", "API key: could not be checked: ") + err.Error())
	}
	auto := say("꺼짐", "off")
	if held.AutoUpdate {
		auto = say("켜짐", "on")
	}
	if !state.CheckedAt.IsZero() {
		auto += ", " + say("마지막 확인 ", "last checked ") + state.CheckedAt.Local().Format("2006-01-02 15:04")
	}
	if state.Problem != "" {
		auto += ", " + say("실패: ", "failed: ") + state.Problem
	}
	fmt.Printf("%s: %s\n\n", say("자동 업데이트", "Automatic updates"), auto)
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
			err = each.disconnect(h)
		}
		if err != nil {
			failed = append(failed, each.name)
			fmt.Printf("  ✗ %s: %v\n", each.name, err)
			continue
		}
		fmt.Printf("  - %s: %s\n", each.name, say("연결을 풀었어요", "disconnected"))
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s: %s", say("연결을 풀지 못해 프로그램을 남겨 뒀어요", "the program was kept because these are still connected"), strings.Join(failed, ", "))
	}
	if shortcut := h.shortcut(); h.ours(shortcut) {
		_ = os.Remove(shortcut)
	}
	for _, path := range []string{h.key(), h.settings(), h.updates(), h.lock(), h.program(), filepath.Dir(h.program()), h.dir} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	fmt.Println(say("모두 지웠어요. API 키는 Thegram 설정에서 취소할 수 있어요.", "Everything was removed. Revoke the API key in Thegram's settings."))
	return nil
}
