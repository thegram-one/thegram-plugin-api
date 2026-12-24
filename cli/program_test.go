package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if text, code, is := scripted(); is {
		fmt.Println(strings.ReplaceAll(text, "$*", strings.Join(os.Args[1:], " ")))
		os.Exit(code)
	}
	if os.Getenv("THEGRAM_TEST_PROGRAM") != "" {
		main()
		return
	}
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME", "PI_CODING_AGENT_DIR", "HERMES_HOME", "THEGRAM_HOME"} {
		os.Unsetenv(name)
	}
	os.Exit(m.Run())
}

func livingIn(dir string) []string { return []string{"HOME=" + dir, "USERPROFILE=" + dir} }

func installHere(t *testing.T, server string) home {
	t.Helper()
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	h := home{t.TempDir()}
	for _, err := range []error{
		writeFile(h.program(), raw, 0o755),
		writeJSON(h.settings(), settings{Server: server, Updates: "http://unused.test"}),
		h.writeKey("good"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestAnAgentStoppedInTheMiddleOfACallStillEndsItsSession(t *testing.T) {
	for answered := range 4 {
		f := newFakeThegram(t)
		h := installHere(t, f.URL)
		command := exec.Command(h.program(), "mcp", "claude")
		command.Env = append(slices.DeleteFunc(os.Environ(), func(each string) bool { return strings.HasPrefix(each, "THEGRAM_") }), "THEGRAM_TEST_PROGRAM=1")
		command.Env = append(command.Env, livingIn(t.TempDir())...)
		in, err := command.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := command.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		answers := bufio.NewScanner(out)
		for id := range answered {
			if _, err := io.WriteString(in, call(id, "x")+"\n"); err != nil || !answers.Scan() {
				t.Fatalf("no answer: %v", err)
			}
		}
		if _, err := io.WriteString(in, call(answered, "slow")+"\n"); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); len(f.calls()) <= answered; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the call never reached Thegram")
			}
		}
		out.Close()
		in.Close()
		close(f.hold)
		if err := command.Wait(); err != nil {
			t.Errorf("the program ended with %v", err)
		}
		calls := f.calls()
		if calls[0].auth != "Bearer good" {
			t.Errorf("the key beside the program was not used: %q", calls[0].auth)
		}
		if calls[len(calls)-1].method != "DELETE " {
			t.Errorf("the session was left open: %+v", calls)
		}
	}
}
