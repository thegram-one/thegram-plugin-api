package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	programName  = "thegram.exe"
	stillRunning = 259
	replaced     = ".replaced-"

	unsafeInHooks = " \t'\"`$&|;<>()^%!*?[]{},=@#"
)

var agentEnvironment map[string]string

func open(process int, access uint32, use func(windows.Handle) error) error {
	held, err := windows.OpenProcess(access, false, uint32(process))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(held)
	return use(held)
}

func alive(process int) bool {
	var code uint32
	err := open(process, windows.PROCESS_QUERY_LIMITED_INFORMATION, func(held windows.Handle) error { return windows.GetExitCodeProcess(held, &code) })
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || err == nil && code == stillRunning
}

func lookUp(process int) (parent int, started string) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, ""
	}
	defer windows.CloseHandle(snapshot)
	each := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &each); err == nil; err = windows.Process32Next(snapshot, &each) {
		if int(each.ProcessID) == process {
			parent = int(each.ParentProcessID)
			break
		}
	}
	var born, ended, kernel, user windows.Filetime
	if open(process, windows.PROCESS_QUERY_LIMITED_INFORMATION, func(held windows.Handle) error {
		return windows.GetProcessTimes(held, &born, &ended, &kernel, &user)
	}) == nil {
		started = startText(born.Nanoseconds(), 0)
	}
	return parent, started
}

func programOf(process int) string {
	path := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(path))
	if open(process, windows.PROCESS_QUERY_LIMITED_INFORMATION, func(held windows.Handle) error {
		return windows.QueryFullProcessImageName(held, 0, &path[0], &size)
	}) != nil {
		return ""
	}
	return windows.UTF16ToString(path[:size])
}

func become(program string, args []string) error {
	signal.Ignore(os.Interrupt)
	command := exec.Command(program, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := command.Run()
	if code := command.ProcessState.ExitCode(); command.ProcessState != nil && code >= 0 {
		os.Exit(code)
	}
	return err
}

func apart() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}

func swapProgram(next, path string) error {
	old, _ := filepath.Glob(path + replaced + "*")
	for _, each := range old {
		_ = os.Remove(each)
	}
	aside := path + replaced + strconv.FormatInt(time.Now().UnixNano(), 36)
	moved := os.Rename(path, aside)
	if moved != nil && !errors.Is(moved, fs.ErrNotExist) {
		return moved
	}
	if err := os.Rename(next, path); err != nil {
		if moved == nil {
			_ = os.Rename(aside, path)
		}
		return err
	}
	_ = os.Remove(aside)
	return nil
}

func dropProgram(path string) error {
	held, _ := filepath.Glob(path + replaced + "*")
	for _, each := range append(held, path) {
		if err := os.Remove(each); err == nil || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		aside, err := os.CreateTemp("", "thegram-*.removed")
		if err != nil {
			return err
		}
		aside.Close()
		if err := os.Remove(aside.Name()); err != nil {
			return err
		}
		if err := os.Rename(each, aside.Name()); err != nil {
			return err
		}
		from, err := windows.UTF16PtrFromString(aside.Name())
		if err != nil {
			return err
		}
		later := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
		later.SysProcAttr = apart()
		later.SysProcAttr.CmdLine = `cmd.exe /d /c "ping -n 4 127.0.0.1 >nul & del /f /q "` + aside.Name() + `""`
		if later.Start() != nil {
			_ = windows.MoveFileEx(from, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
			continue
		}
		_ = later.Process.Release()
	}
	return nil
}

func hookProgram(path string) string {
	if strings.ContainsAny(path, unsafeInHooks) {
		if short, err := shortPath(path); err == nil {
			path = short
		}
	}
	return filepath.ToSlash(path)
}

func shortPath(path string) (string, error) {
	long, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	short := make([]uint16, windows.MAX_LONG_PATH)
	size, err := windows.GetShortPathName(long, &short[0], uint32(len(short)))
	if err != nil {
		return "", err
	}
	return windows.UTF16ToString(short[:size]), nil
}

func systemKorean() bool {
	languages, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	return err == nil && len(languages) > 0 && strings.HasPrefix(languages[0], "ko")
}

func openPage(page string) bool {
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", page).Start() == nil
}
