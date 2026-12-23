package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	shortTemp = ""
	marker    = "\nTHEGRAM-TEST-SAYS:"
	tail      = 400
)

func scripted() (string, int, bool) {
	own, err := os.Executable()
	if err != nil {
		return "", 0, false
	}
	raw, err := os.ReadFile(own)
	if err != nil {
		return "", 0, false
	}
	end := string(raw[max(0, len(raw)-tail):])
	at := strings.LastIndex(end, marker)
	if at < 0 {
		return "", 0, false
	}
	code, text, _ := strings.Cut(end[at+len(marker):], ":")
	number, err := strconv.Atoi(code)
	return text, number, err == nil
}

func saying(text string, code int) string {
	own, err := os.Executable()
	if err != nil {
		panic(err)
	}
	raw, err := os.ReadFile(own)
	if err != nil {
		panic(err)
	}
	return string(raw) + marker + strconv.Itoa(code) + ":" + text
}

func gitBash() string {
	return filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
}

func throughShell(command string) *exec.Cmd { return exec.Command(gitBash(), "-c", command) }

func installer(arguments ...string) *exec.Cmd {
	return exec.Command("powershell", append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "install.ps1"}, arguments...)...)
}

func inDesktopApp(version string) []string {
	return []string{"AppData", "Roaming", "Claude", "claude-code", version, "claude.exe"}
}

func TestAHookRunsInEveryShellAnAgentMayUse(t *testing.T) {
	for _, folder := range []string{"plain", "김민지", "Kim Min's folder"} {
		h := home{filepath.Join(t.TempDir(), folder)}
		if err := writeFile(h.program(), []byte(saying("ran $*", 0)), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, shell := range map[string][]string{
			"git bash":           {gitBash(), "-c"},
			"windows powershell": {"powershell", "-NoProfile", "-Command"},
			"powershell":         {"pwsh", "-NoProfile", "-Command"},
			"cmd":                {"cmd", "/d", "/c"},
		} {
			said, err := exec.Command(shell[0], append(shell[1:], h.hookCommand())...).CombinedOutput()
			if got := strings.TrimSpace(string(said)); err != nil || got != "ran hook" {
				t.Errorf("%s in %q: %s said %q (%v)", h.hookCommand(), folder, name, got, err)
			}
		}
	}
}

func TestHooksAreNotPutForAFolderAShellWouldReadAsCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := (home{`C:\Users\a & b\.thegram`}).putHooks(path, []string{"Stop"}, steering{wakes: true}); err == nil || exists(path) {
		t.Errorf("put hooks: %v", err)
	}
}

func TestARunningProgramIsReplacedAndRemoved(t *testing.T) {
	h := installHere(t, "http://unused.test")
	command := exec.Command(h.program(), "mcp", "claude")
	command.Env = append(os.Environ(), "THEGRAM_TEST_PROGRAM=1", "THEGRAM_HOME="+h.dir)
	in, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	next := filepath.Join(h.dir, "next.exe")
	if err := os.WriteFile(next, []byte(saying("next", 0)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.copyProgram(next); err != nil {
		t.Fatalf("while it runs: %v", err)
	}
	if said, err := exec.Command(h.program()).Output(); err != nil || strings.TrimSpace(string(said)) != "next" {
		t.Errorf("the next program said %q (%v)", said, err)
	}
	if err := dropProgram(h.program()); err != nil {
		t.Errorf("removing it: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Dir(h.program())); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	in.Close()
	if err := command.Wait(); err != nil {
		t.Errorf("the running program ended with %v", err)
	}
}

func TestAProcessIsKnownByItsParentAndItsStart(t *testing.T) {
	parent, started := lookUp(os.Getpid())
	if parent != os.Getppid() || started == "" || !alive(os.Getpid()) || !alive(parent) {
		t.Errorf("%d %q", parent, started)
	}
	ended := exec.Command("cmd", "/c", "exit")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	if alive(ended.Process.Pid) {
		t.Error("an ended process is alive")
	}
}
