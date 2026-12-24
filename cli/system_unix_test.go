//go:build !windows

package main

import (
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const shortTemp = "/tmp"

func scripted() (string, int, bool) { return "", 0, false }

func saying(text string, code int) string {
	return "#!/bin/sh\necho \"" + text + "\"\nexit " + strconv.Itoa(code) + "\n"
}

func throughShell(command string) *exec.Cmd { return exec.Command("/bin/sh", "-c", command) }

func installer(arguments ...string) *exec.Cmd {
	return exec.Command("sh", append([]string{"install.sh"}, arguments...)...)
}

func inDesktopApp(version string) []string {
	return []string{"Library", "Application Support", "Claude", "claude-code", version, "claude.app", "Contents", "MacOS", "claude"}
}

func oddName(random *rand.Rand) string {
	letters := []rune("ab-_.~ '\"\\$`!&|;<>()[]{}*?#=%^@,:\t\n한é😀")
	name := make([]rune, 1+random.IntN(8))
	for at := range name {
		name[at] = letters[random.IntN(len(letters))]
	}
	return string(name)
}

func TestAShellRunsTheProgramOfEveryFolder(t *testing.T) {
	random := seeded(1)
	var words []string
	want := ""
	for range 5000 {
		h := home{"/u/" + oddName(random)}
		words = append(words, strings.TrimSuffix(h.hookCommand(), " hook"))
		want += h.program() + "\x00"
	}
	command := exec.Command("/bin/sh")
	command.Stdin = strings.NewReader("printf '%s\\0' " + strings.Join(words, " ") + "\n")
	if said, err := command.Output(); err != nil || string(said) != want {
		t.Errorf("a shell reads another program: %v", err)
	}
}

func TestAConnectionIsFoundInEveryFolder(t *testing.T) {
	random := seeded(2)
	short, err := os.MkdirTemp(shortTemp, "tg")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(short)
	for range 100 {
		h := home{filepath.Join(short, "x"+oddName(random))}
		listener, err := h.listen(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if got := h.socketsOf(os.Getpid()); len(got) != 1 || got[0] != listener.Addr().String() {
			t.Errorf("%q: found %q", h.dir, got)
		}
		if got := h.socketsOf(os.Getpid() / 10); len(got) != 0 {
			t.Errorf("another agent's connection was found: %q", got)
		}
		listener.Close()
	}
}

func TestUpdatesBesideEachOtherLeaveOneWholeProgram(t *testing.T) {
	f, h := newFakeOTA(t)
	f.publish(5, "2", program("2"), nil)
	var running sync.WaitGroup
	for range 8 {
		running.Go(func() {
			var state updateState
			if got, err := h.advance(t.Context(), &state); err != nil && !errors.Is(err, syscall.ETXTBSY) || got != "" && got != "2" {
				t.Errorf("%q %v", got, err)
			}
		})
	}
	ended := make(chan struct{})
	go func() { running.Wait(); close(ended) }()
	for open := true; open; {
		select {
		case <-ended:
			open = false
		default:
		}
		if held := h.installedProgram(t); held != program("1") && held != program("2") {
			t.Fatalf("a program in parts: %q", held)
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(h.program())); len(left) != 1 || h.installedProgram(t) != program("2") {
		t.Errorf("left %v", left)
	}
}

func TestAHookOfAProgramInAnOddFolderIsQuoted(t *testing.T) {
	h := home{"/Users/Kim's Mac/.thegram"}
	if got := h.hookCommand(); got != `'/Users/Kim'\''s Mac/.thegram/bin/thegram' hook` {
		t.Error(got)
	}
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := h.putHooks(path, []string{"Stop"}, true); err != nil {
		t.Fatal(err)
	}
	if err := h.dropHooks(path); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "thegram") {
		t.Errorf("left behind: %s", raw)
	}
}
