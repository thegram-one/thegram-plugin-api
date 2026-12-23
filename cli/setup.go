package main

import (
	"errors"
	"flag"
	"fmt"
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
	list := flags.String("agents", "", say("연결할 에이전트 (쉼표로 구분, all, none)", "agents to connect (comma-separated, all or none)"))
	auto := flags.String("auto-update", "", "on | off")
	hooks := flags.String("hooks", "", "on | off")
	flags.StringVar(&held.Server, "server", held.Server, say("Thegram 주소", "Thegram address"))
	flags.StringVar(&held.Updates, "updates", held.Updates, say("업데이트 서버 주소", "update server address"))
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
	wanted := wishes{autoUpdate: *auto == "on" || *auto == "" && (first || held.AutoUpdate), hooks: *hooks != "off"}
	if *list != "" {
		if wanted.agents, err = named(*list, present); err != nil {
			return err
		}
	} else if wanted.agents, err = chooseAgents(present, first); err != nil {
		return err
	}
	if *hooks == "" && terminal() {
		if err := chooseHooks(&wanted.hooks); err != nil {
			return err
		}
	}
	if *auto == "" {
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
		return say("로그인(OAuth)으로 연결됨", "connected by sign-in (OAuth)")
	}
	return say("연결 안 됨", "not connected")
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
			return nil, fmt.Errorf("%s: %s", id, say("이 컴퓨터에서 찾지 못했어요", "not found on this computer"))
		case present[at].err != nil:
			return nil, fmt.Errorf("%s: %s", id, present[at].describe())
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func chooseAgents(present []found, first bool) ([]string, error) {
	var options []huh.Option[string]
	for _, each := range present {
		label, chosen := each.name, first || each.link != unlinked
		if each.link == linkedByOAuth {
			label, chosen = label+say(" (고르면 로그인 연결을 이 도구로 바꿔요)", " (choosing it replaces the sign-in connection)"), false
		}
		if each.err == nil {
			options = append(options, huh.NewOption(label, each.id).Selected(chosen))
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

func chooseHooks(hooks *bool) error {
	return huh.NewConfirm().
		Title(say("에이전트가 일하는 모습을 Thegram에서 볼까요?", "See your agents at work in Thegram?")).
		Description(say("일하는 중·기다리는 중·쉬는 중과 폴더 이름을 보여 주고, 에이전트가 맡은 할 일에 달린 댓글을 바로 전해 줘요. 끝낼 때 닫지 않은 할 일도 알려 줘요. 명령, 파일 내용, 대화는 보내지 않아요.", "Shows working, waiting or idle with the folder's name, passes an agent the comments on its task as they come, and reminds it of a task it left open. Commands, file contents and conversations are not sent.")).
		Affirmative(say("네", "Yes")).Negative(say("아니요", "No")).Value(hooks).Run()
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
				fmt.Printf("  - %s: %s\n", each.name, say("연결을 풀었어요", "disconnected"))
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
			fmt.Println("    " + say("Codex는 새 훅을 한 번 승인해야 써요: Codex에서 /hooks", "Codex uses new hooks after you approve them once: /hooks in Codex"))
		}
	}
	fmt.Println()
	if done > 0 {
		fmt.Println(say("새로 시작하는 세션부터 Thegram을 쓸 수 있어요.", "Sessions you start from now on can use Thegram."))
	}
	if wanted.autoUpdate {
		fmt.Println(say("자동 업데이트: 켜짐", "Automatic updates: on"))
	} else {
		fmt.Println(say("자동 업데이트: 꺼짐. 직접 업데이트하기: ", "Automatic updates: off. Update yourself: ") + h.called() + " update")
	}
	fmt.Println(hooksLine(wanted.hooks))
	fmt.Println(say("선택 바꾸기: ", "Change this later: ") + h.called() + " setup")
	if len(failed) > 0 {
		return fmt.Errorf("%s: %s", say("연결하지 못했어요", "could not connect"), strings.Join(failed, ", "))
	}
	return nil
}

func hooksLine(on bool) string {
	if on {
		return say("일하는 모습 보기: 켜짐", "Agents at work in Thegram: on")
	}
	return say("일하는 모습 보기: 꺼짐", "Agents at work in Thegram: off")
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
	fmt.Printf("%s: %s\n", say("자동 업데이트", "Automatic updates"), auto)
	fmt.Print(hooksLine(held.Hooks))
	if !held.Hooks {
		fmt.Print(say(". 켜기: ", ". Turn it on: ") + h.called() + " setup")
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
		fmt.Printf("  - %s: %s\n", each.name, say("연결을 풀었어요", "disconnected"))
	}
	if len(failed) > 0 {
		return fmt.Errorf("%s: %s", say("연결을 풀지 못해 프로그램을 남겨 뒀어요", "the program was kept because these are still connected"), strings.Join(failed, ", "))
	}
	if shortcut := h.shortcut(); h.ours(shortcut) {
		_ = os.Remove(shortcut)
	}
	if err := os.RemoveAll(h.sockets()); err != nil {
		return err
	}
	for _, path := range []string{h.key(), h.settings(), h.updates(), h.lock(), h.program(), filepath.Dir(h.program()), h.dir} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	fmt.Println(say("모두 지웠어요. API 키는 Thegram 설정에서 취소할 수 있어요.", "Everything was removed. Revoke the API key in Thegram's settings."))
	if removal := packageRemoval(); removal != "" {
		fmt.Println(say("패키지는 이 명령으로 지워요: ", "Remove the package with: ") + removal)
	}
	return nil
}
