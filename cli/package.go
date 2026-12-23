package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func versionOf(text string) ([]int, bool) {
	parts := make([]int, 3)
	_, err := fmt.Sscanf(text, "%d.%d.%d", &parts[0], &parts[1], &parts[2])
	return parts, err == nil
}

func compareVersions(one, other string) int {
	left, known := versionOf(one)
	right, alsoKnown := versionOf(other)
	if !known || !alsoKnown {
		return 0
	}
	return slices.Compare(left, right)
}

func ownProgram() (string, error) {
	own, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(own)
}

// useNewest hands over to the installed program when that is newer. Only setup and update put this one in its place:
// every running agent depends on that file, and any other command may come from a build somebody is trying out.
func (h home) useNewest(args []string) error {
	own, err := ownProgram()
	if err != nil {
		return err
	}
	held, err := filepath.EvalSymlinks(h.program())
	if err != nil || held == own || !h.installed() {
		return nil
	}
	said, err := exec.Command(held, "version").Output()
	differs := compareVersions(strings.TrimSpace(string(said)), release)
	switch installs := len(args) > 0 && (args[0] == "setup" || args[0] == "update"); {
	case err == nil && differs > 0:
		return become(held, args)
	case installs && (err != nil || differs < 0):
		return h.copyProgram(own)
	}
	return nil
}

func (h home) copyProgram(from string) error {
	raw, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	next, err := putAside(h.program(), raw, 0o755)
	if err != nil {
		return err
	}
	defer os.Remove(next)
	return swapProgram(next, h.program())
}

func packageRemoval() string {
	path, err := exec.LookPath(serverName)
	if err != nil {
		return ""
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return ""
	}
	switch path = filepath.ToSlash(path); {
	case strings.Contains(path, "/_npx/"):
		return ""
	case strings.Contains(path, "/node_modules/"):
		return "npm uninstall -g thegram"
	case strings.Contains(path, "/Cellar/"):
		return "brew uninstall thegram"
	}
	return ""
}
