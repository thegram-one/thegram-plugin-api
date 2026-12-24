//go:build !windows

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

const shortTemp = "/tmp"

func scripted() (string, int, bool) { return "", 0, false }

func saying(text string, code int) string {
	return "#!/bin/sh\necho \"" + text + "\"\nexit " + strconv.Itoa(code) + "\n"
}

func throughShell(command string) *exec.Cmd { return exec.Command("/bin/sh", "-c", command) }

func TestARenewalOutlivesTheSessionThatBeganIt(t *testing.T) {
	h, environment, _ := hookedHome(t)
	short, bin := filepath.Dir(h.dir), t.TempDir()
	if err := writeJSON(h.settings(), settings{Server: "http://unused.test", Updates: "http://unused.test", Hooks: true, HookedBy: "0.3.1"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "omp"), []byte("#!/bin/sh\nsleep 1\necho '{}'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", short)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	if err := ompEntry(h); err != nil {
		t.Fatal(err)
	}
	session := exec.Command(h.program(), "mcp", "omp")
	session.Env = append(environment, "THEGRAM_HOME="+h.dir, "PI_CODING_AGENT_DIR=", "PATH="+bin+":/usr/bin:/bin")
	session.Stdin = strings.NewReader("")
	if err := session.Run(); err != nil {
		t.Fatal(err)
	}
	if exists(ompExtension()) {
		t.Fatal("the renewal was over before the session")
	}
	for range 100 {
		if held, err := h.readSettings(); err == nil && held.HookedBy == release && !exists(h.lock()) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !exists(ompExtension()) || exists(h.lock()) {
		t.Errorf("the renewal ended with the session that began it: extension %v, lock %v", exists(ompExtension()), exists(h.lock()))
	}
}

func installer(arguments ...string) *exec.Cmd {
	return exec.Command("sh", append([]string{"install.sh"}, arguments...)...)
}

func inDesktopApp(version string) []string {
	return []string{"Library", "Application Support", "Claude", "claude-code", version, "claude.app", "Contents", "MacOS", "claude"}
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
