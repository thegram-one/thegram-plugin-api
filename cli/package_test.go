package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildProgram(t *testing.T, version, path string) {
	t.Helper()
	if said, err := exec.Command("go", "build", "-ldflags", "-X main.release="+version, "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
}

func TestThePackageAndTheInstalledProgramSettleOnTheNewest(t *testing.T) {
	dir := t.TempDir()
	older, newer := filepath.Join(dir, "older"+filepath.Ext(programName)), filepath.Join(dir, "newer"+filepath.Ext(programName))
	buildProgram(t, "0.9.0", older)
	buildProgram(t, "0.10.0", newer)
	for name, each := range map[string]struct {
		packaged, installed, answered, left, updated string
		settled                                      bool
	}{
		"the installed one updated itself": {older, newer, "0.10.0", "0.10.0", "0.10.0", true},
		"the package was upgraded":         {newer, older, "0.10.0", "0.9.0", "0.10.0", true},
		"setup has not run yet":            {newer, older, "0.10.0", "0.9.0", "0.9.0", false},
	} {
		t.Run(name, func(t *testing.T) {
			h := home{t.TempDir()}
			if err := h.copyProgram(each.installed); err != nil {
				t.Fatal(err)
			}
			if each.settled {
				if err := writeJSON(h.settings(), settings{Server: "http://unused.test", Updates: "http://unused.test"}); err != nil {
					t.Fatal(err)
				}
			}
			run := func(program, asked string) (string, error) {
				command := exec.Command(program, asked)
				command.Env = append(os.Environ(), "THEGRAM_HOME="+h.dir)
				said, err := command.CombinedOutput()
				return strings.TrimSpace(string(said)), err
			}
			says := func(program string) string {
				said, err := run(program, "version")
				if err != nil {
					t.Fatalf("%v: %s", err, said)
				}
				return said
			}
			if answered := says(each.packaged); answered != each.answered {
				t.Errorf("the package answered as %s", answered)
			}
			if left := says(h.program()); left != each.left {
				t.Errorf("asked for its version, it left %s installed", left)
			}
			_, _ = run(each.packaged, "update")
			if updated := says(h.program()); updated != each.updated {
				t.Errorf("the update left %s installed", updated)
			}
		})
	}
}

func TestAProgramFromANewerPackageIsNotReplacedByAnOlderRelease(t *testing.T) {
	held := release
	release = "0.10.0"
	t.Cleanup(func() { release = held })
	f, h := newFakeOTA(t)
	f.publish(7, "0.9.0", program("0.9.0"), nil)
	if installed, err := h.update(t.Context()); err != nil || installed != "" {
		t.Fatalf("%q %v", installed, err)
	}
	if h.installedProgram(t) != program("1") {
		t.Fatal("an older release replaced the program")
	}
	f.publish(8, "0.11.0", program("0.11.0"), nil)
	if installed, err := h.update(t.Context()); err != nil || installed != "0.11.0" {
		t.Fatalf("%q %v", installed, err)
	}
}
