package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	defaultServer  = "https://vault.thegram.one"
	defaultUpdates = "https://ota.thegram.one"
	keysPage       = "/settings/ai-connect"
)

var keyShape = regexp.MustCompile(`^tgk_[0-9A-Za-z]{32}_[0-9A-Za-z]{64}$`)

type settings struct {
	Server     string `json:"server"`
	Updates    string `json:"updates"`
	AutoUpdate bool   `json:"auto_update"`
	Hooks      bool   `json:"hooks"`
	HookedBy   string `json:"hooked_by,omitempty"`
}

type home struct {
	dir string
}

func openHome() (home, error) {
	if dir := os.Getenv("THEGRAM_HOME"); dir != "" {
		return home{dir}, nil
	}
	user, err := os.UserHomeDir()
	usual := home{filepath.Join(user, ".thegram")}
	if own, err := os.Executable(); err == nil {
		if own, err = filepath.EvalSymlinks(own); err == nil && filepath.Base(filepath.Dir(own)) == "bin" {
			if beside := (home{filepath.Dir(filepath.Dir(own))}); beside.installed() && beside.dir != realPath(usual.dir) {
				return beside, nil
			}
		}
	}
	if err != nil {
		return home{}, err
	}
	return usual, nil
}

func (h home) program() string  { return filepath.Join(h.dir, "bin", programName) }
func (h home) settings() string { return filepath.Join(h.dir, "config.json") }
func (h home) key() string      { return filepath.Join(h.dir, "credentials") }
func (h home) updates() string  { return filepath.Join(h.dir, "update.json") }
func (h home) lock() string     { return filepath.Join(h.dir, "update.lock") }
func (h home) installed() bool  { return exists(h.settings()) }

func (h home) serverFor(agent string) []string { return []string{h.program(), "mcp", agent} }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func newestIn(dir, pattern string) []string {
	held, _ := fs.Glob(os.DirFS(dir), pattern)
	for at, each := range held {
		held[at] = filepath.Join(dir, filepath.FromSlash(each))
	}
	slices.SortFunc(held, func(one, other string) int { return changed(other).Compare(changed(one)) })
	return held
}

func changed(path string) time.Time {
	held, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return held.ModTime()
}

func (h home) readSettings() (settings, error) {
	held := settings{Server: defaultServer, Updates: defaultUpdates}
	err := readJSON(h.settings(), &held)
	return held, err
}

func (h home) readKey() (string, error) {
	raw, err := os.ReadFile(h.key())
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(raw)), err
}

func (h home) writeKey(key string) error {
	return writeFile(h.key(), []byte(key+"\n"), 0o600)
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(raw, '\n'), 0o600)
}

func writeFile(path string, raw []byte, mode fs.FileMode) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	next, err := putAside(path, raw, mode)
	if err != nil {
		return err
	}
	defer os.Remove(next)
	return os.Rename(next, path)
}

func putAside(path string, raw []byte, mode fs.FileMode) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	suffix := ""
	if filepath.Base(path) == programName {
		suffix = filepath.Ext(programName)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".thegram-*"+suffix)
	if err != nil {
		return "", err
	}
	_, err = temp.Write(raw)
	if err == nil {
		err = temp.Chmod(mode)
	}
	if err == nil {
		err = temp.Sync()
	}
	if closed := temp.Close(); err == nil {
		err = closed
	}
	if err != nil {
		os.Remove(temp.Name())
	}
	return temp.Name(), err
}
