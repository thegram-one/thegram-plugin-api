package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"

	"charm.land/huh/v2"
)

var release = "dev"

//go:embed licenses.txt
var licenses string

func main() {
	err := start(os.Args[1:])
	if errors.Is(err, huh.ErrUserAborted) {
		err = errors.New(say("그만뒀어요. 바뀐 것은 없어요", "stopped; nothing was changed"))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "thegram: "+err.Error())
		os.Exit(1)
	}
}

func start(args []string) error {
	h, err := openHome()
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "hook" {
		if len(args) > 1 && args[1] == "wait" {
			os.Exit(h.waitForTalk(os.Stdin, os.Stderr))
		}
		h.hook(os.Stdin, os.Stdout)
		return nil
	}
	if err := h.useNewest(args); err != nil {
		return err
	}
	command := "status"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	} else if !h.installed() {
		command = "setup"
	}
	switch command {
	case "mcp":
		return h.serveMCP(strings.Join(args, " "))
	case "watch":
		return h.serveWatch(args, os.Stdin, os.Stdout)
	case "setup":
		return h.setup(args)
	case "status":
		return h.status()
	case "key":
		return h.replaceKey()
	case "update":
		return h.updateNow(len(args) > 0 && args[0] == "--quiet")
	case "uninstall":
		return h.uninstall()
	case "self-test":
		return h.selfTest()
	case "version", "--version", "-v":
		fmt.Println(release)
		return nil
	case "licenses":
		fmt.Print(licenses)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage())
		return nil
	}
	return fmt.Errorf("%s: %s\n\n%s", say("없는 명령", "unknown command"), command, usage())
}

func usage() string {
	return say(`사용법: thegram <명령>

  setup      코딩 에이전트를 찾아 Thegram에 연결해요 (다시 실행하면 선택을 바꿔요)
  status     연결 상태와 버전을 보여요
  key        API 키를 바꿔요
  update     지금 업데이트해요
  uninstall  모든 연결과 이 프로그램을 지워요
  version    버전을 보여요

에이전트 하나만 더하기: thegram setup --add claude
목록에 없는 에이전트: MCP 서버로 "thegram mcp <에이전트 이름>"을 등록해요
`, `Usage: thegram <command>

  setup      find the coding agents on this computer and connect them (run again to change)
  status     show the connections and the version
  key        replace the API key
  update     update now
  uninstall  remove every connection and this program
  version    show the version

Connect one more agent: thegram setup --add claude
An agent that is not listed: register "thegram mcp <agent name>" as its MCP server
`)
}

func stayLight() {
	runtime.GOMAXPROCS(min(2, runtime.GOMAXPROCS(0)))
	debug.SetGCPercent(25)
}

func (h home) serveMCP(agent string) error {
	stayLight()
	chosen, err := h.readSettings()
	if err != nil {
		return err
	}
	h.updateBehind()
	if chosen.Hooks && chosen.HookedBy != release {
		go h.renewHooks()
	}
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	r := newRelay(chosen.Server, agent, h.readKey, os.Stdout)
	switch process := agentProcess(); {
	case !chosen.Hooks:
	case watchesItself(agent):
		key, err := h.readKey()
		if err != nil {
			return err
		}
		r.session, r.outlived = sharedSession(agent, key, process), func() bool { return alive(process) }
	case hooked(agent):
		h.watch(r, agent, process)
	default:
		r.follow()
	}
	return r.serve(ctx, os.Stdin)
}

var hello = fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"thegram-cli","version":%q}}}`, release)

type refusal string

func (r refusal) Error() string { return string(r) }

func refused(err error) bool {
	_, is := errors.AsType[refusal](err)
	return is
}

func greet(server, key string) error {
	var out bytes.Buffer
	r := newRelay(server, "", func() (string, error) { return key, nil }, &out)
	ctx, cancel := context.WithTimeout(context.Background(), probeLimit)
	defer cancel()
	var sent message
	if err := json.Unmarshal([]byte(hello), &sent); err != nil {
		return err
	}
	response, err := r.post(ctx, sent, messageParams{}, []byte(hello))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case 200:
		return nil
	case 401, 403:
		return refusal("HTTP " + response.Status)
	}
	return fmt.Errorf("Thegram answered HTTP %d", response.StatusCode)
}

func (h home) selfTest() error {
	chosen, err := h.readSettings()
	if err != nil {
		return err
	}
	key, err := h.readKey()
	if err != nil {
		return err
	}
	if err := greet(chosen.Server, key); err != nil && !refused(err) {
		return err
	}
	fmt.Println(release)
	return nil
}

func (h home) updateNow(quiet bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), updateLimit)
	defer cancel()
	version, err := h.update(ctx)
	switch {
	case quiet || err != nil:
		return err
	case version == "":
		fmt.Println(say("이미 최신이에요", "Already up to date") + ": " + release)
	default:
		fmt.Printf("%s: %s → %s\n", say("업데이트했어요", "Updated"), release, version)
	}
	return nil
}
