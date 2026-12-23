package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInstallerPutsTheProgramOfThisSystem(t *testing.T) {
	served := saying("ran $*", 0)
	var gone atomic.Bool
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gone.Load() || r.URL.Path != "/cli/"+target() {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(served))
	}))
	defer web.Close()
	h := home{t.TempDir() + "/held here"}
	install := func() (string, error) {
		command := installer("--agents", "claude,codex", "--auto-update", "on")
		command.Env = append(os.Environ(), "THEGRAM_HOME="+h.dir, "THEGRAM_UPDATES="+web.URL)
		said, err := command.CombinedOutput()
		return strings.TrimSpace(string(said)), err
	}
	if said, err := install(); err != nil || said != "ran setup --agents claude,codex --auto-update on" {
		t.Fatalf("%q %v", said, err)
	}
	if held, err := os.Stat(h.dir); err != nil || runtime.GOOS != "windows" && held.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", held, err)
	}
	gone.Store(true)
	if said, err := install(); err == nil {
		t.Fatalf("a failed download went on: %q", said)
	}
	left, err := os.ReadDir(h.dir + "/bin")
	if placed := runtime.GOOS != "windows"; err != nil || placed != (len(left) == 1) || placed && h.installedProgram(t) != served {
		t.Fatalf("%v %v", left, err)
	}
}
