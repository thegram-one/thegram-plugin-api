package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	updateEvery   = time.Hour
	updateLimit   = 5 * time.Minute
	lockLimit     = 10 * time.Minute
	probeLimit    = 30 * time.Second
	programLimit  = 64 << 20
	manifestLimit = 1 << 20
	platform      = "cli"
	channel       = "stable"
)

var releaseKey = "y8X7w0iUd6k58kgCq5u1sV1zWCmRlSJ30mIaxnllH+0="

type updateState struct {
	Sequence  uint64    `json:"sequence"`
	ETag      string    `json:"etag"`
	Version   string    `json:"version"`
	CheckedAt time.Time `json:"checked_at"`
	Program   string    `json:"program"`
	Problem   string    `json:"problem,omitempty"`
}

func (s updateState) due() bool { return time.Since(s.CheckedAt).Abs() >= updateEvery }

type manifest struct {
	Schema   string `json:"schema"`
	Platform string `json:"platform"`
	Channel  string `json:"channel"`
	Sequence uint64 `json:"sequence"`
	Version  string `json:"version"`
	Files    map[string]struct {
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	} `json:"files"`
}

func target() string { return runtime.GOOS + "-" + runtime.GOARCH + "/thegram" }

func openManifest(body []byte) (*manifest, error) {
	var envelope struct {
		Manifest  []byte `json:"manifest"`
		Signature []byte `json:"signature"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(releaseKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("this build has no release key")
	}
	if !ed25519.Verify(key, envelope.Manifest, envelope.Signature) {
		return nil, errors.New("the release is not signed by Thegram")
	}
	var held manifest
	if err := json.Unmarshal(envelope.Manifest, &held); err != nil {
		return nil, err
	}
	if held.Schema != "ThegramOTA/1" || held.Platform != platform || held.Channel != channel {
		return nil, fmt.Errorf("the release is for %s/%s", held.Platform, held.Channel)
	}
	return &held, nil
}

func (h home) lockUpdates() (func(), error) {
	if held, err := os.Stat(h.lock()); err == nil && time.Since(held.ModTime()).Abs() > lockLimit {
		os.Remove(h.lock())
	}
	file, err := os.OpenFile(h.lock(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	file.Close()
	return func() { os.Remove(h.lock()) }, nil
}

func (h home) update(ctx context.Context) (string, error) {
	unlock, err := h.lockUpdates()
	if errors.Is(err, fs.ErrExist) {
		return "", errors.New("another update is running")
	}
	if err != nil {
		return "", err
	}
	defer unlock()
	var state updateState
	if err := readJSON(h.updates(), &state); err != nil {
		return "", err
	}
	state.CheckedAt, state.Problem = time.Now().UTC(), ""
	installed, err := h.advance(ctx, &state)
	if err != nil {
		state.Problem = err.Error()
	}
	return installed, errors.Join(err, writeJSON(h.updates(), state))
}

func (h home) advance(ctx context.Context, state *updateState) (string, error) {
	chosen, err := h.readSettings()
	if err != nil {
		return "", err
	}
	origin := strings.TrimSuffix(chosen.Updates, "/")
	held, err := hashOf(h.program())
	if err != nil {
		return "", err
	}
	placed := held != state.Program
	if placed {
		state.Sequence, state.ETag = 0, ""
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/v1/ota/manifest?platform="+platform+"&channel="+channel+"&shell=1", nil)
	if err != nil {
		return "", err
	}
	if state.ETag != "" {
		request.Header.Set("If-None-Match", state.ETag)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified, http.StatusNotFound:
		return "", nil
	default:
		return "", fmt.Errorf("the update server answered HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, manifestLimit))
	if err != nil {
		return "", err
	}
	next, err := openManifest(body)
	if err != nil {
		return "", err
	}
	if next.Sequence <= state.Sequence || placed && compareVersions(next.Version, release) < 0 {
		return "", nil
	}
	file, offered := next.Files[target()]
	if !offered {
		return "", fmt.Errorf("release %s has no program for %s-%s", next.Version, runtime.GOOS, runtime.GOARCH)
	}
	accept := func() {
		state.Sequence, state.ETag, state.Version, state.Program = next.Sequence, response.Header.Get("ETag"), next.Version, file.SHA256
	}
	if held == file.SHA256 {
		accept()
		return "", nil
	}
	candidate, err := h.download(ctx, origin+"/v1/ota/files/"+file.SHA256, file.SHA256, file.Size)
	if err != nil {
		return "", err
	}
	defer os.Remove(candidate)
	if err := probe(ctx, candidate, next.Version); err != nil {
		return "", fmt.Errorf("release %s did not start here, so %s stays: %w", next.Version, release, err)
	}
	if err := swapProgram(candidate, h.program()); err != nil {
		return "", err
	}
	accept()
	return next.Version, nil
}

func (h home) download(ctx context.Context, url, sum string, size int64) (path string, err error) {
	if size <= 0 || size > programLimit {
		return "", fmt.Errorf("the program is %d bytes", size)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the program download answered HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(filepath.Dir(h.program()), ".thegram-*"+filepath.Ext(programName))
	if err != nil {
		return "", err
	}
	defer func() {
		if closed := file.Close(); err == nil {
			err = closed
		}
		if err != nil {
			os.Remove(file.Name())
		}
	}()
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, digest), io.LimitReader(response.Body, size+1))
	if err != nil {
		return "", err
	}
	if written != size || hex.EncodeToString(digest.Sum(nil)) != sum {
		return "", errors.New("the downloaded program is not the signed one")
	}
	if err := file.Chmod(0o755); err != nil {
		return "", err
	}
	return file.Name(), file.Sync()
}

func probe(ctx context.Context, program, version string) error {
	ctx, cancel := context.WithTimeout(ctx, probeLimit)
	defer cancel()
	said, err := exec.CommandContext(ctx, program, "self-test").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(said)))
	}
	if got := strings.TrimSpace(string(said)); got != version {
		return fmt.Errorf("it says it is %q", got)
	}
	return nil
}

func hashOf(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func (h home) updateBehind() {
	chosen, err := h.readSettings()
	if err != nil || !chosen.AutoUpdate {
		return
	}
	var state updateState
	if readJSON(h.updates(), &state) != nil || !state.due() {
		return
	}
	command := exec.Command(h.program(), "update", "--quiet")
	command.SysProcAttr = apart()
	if command.Start() == nil {
		_ = command.Process.Release()
	}
}
