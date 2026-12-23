//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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

func TestAHookOfAProgramInAnOddFolderIsQuoted(t *testing.T) {
	h := home{"/Users/Kim's Mac/.thegram"}
	if got := h.hookCommand(); got != `'/Users/Kim'\''s Mac/.thegram/bin/thegram' hook` {
		t.Error(got)
	}
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := h.putHooks(path, []string{"Stop"}, steering{wakes: true}); err != nil {
		t.Fatal(err)
	}
	if err := h.dropHooks(path); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "thegram") {
		t.Errorf("left behind: %s", raw)
	}
}
