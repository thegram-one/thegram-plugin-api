//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
)

const (
	programName   = "thegram"
	unsafeInHooks = "\x00"
)

var (
	agentEnvironment = map[string]string{processVariable: "!echo $PPID"}
	plainPath        = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
)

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

func openPage(page string) bool {
	switch {
	case runtime.GOOS == "darwin":
		return exec.Command("open", page).Run() == nil
	case os.Getenv("DISPLAY")+os.Getenv("WAYLAND_DISPLAY") != "":
		return exec.Command("xdg-open", page).Start() == nil
	}
	return false
}
