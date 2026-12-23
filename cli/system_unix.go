//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

const (
	programName   = "thegram"
	unsafeInHooks = "\x00"
)

var agentEnvironment = map[string]string{processVariable: "!echo $PPID"}

func alive(process int) bool { return !errors.Is(syscall.Kill(process, 0), syscall.ESRCH) }

func become(program string, args []string) error {
	return syscall.Exec(program, append([]string{program}, args...), os.Environ())
}

func apart() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func swapProgram(next, path string) error { return os.Rename(next, path) }

func dropProgram(path string) error { return os.Remove(path) }

func hookProgram(path string) string {
	if plainPath.MatchString(path) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func systemKorean() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	said, err := exec.Command("defaults", "read", "-g", "AppleLocale").Output()
	return err == nil && strings.HasPrefix(string(said), "ko")
}

func openPage(page string) {
	switch {
	case runtime.GOOS == "darwin":
		_ = exec.Command("open", page).Start()
	case os.Getenv("DISPLAY")+os.Getenv("WAYLAND_DISPLAY") != "":
		_ = exec.Command("xdg-open", page).Start()
	}
}
