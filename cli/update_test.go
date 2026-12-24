package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeOTA struct {
	*httptest.Server
	t        *testing.T
	signer   ed25519.PrivateKey
	manifest []byte
	files    map[string]string
	fetched  atomic.Int32
}

func program(version string) string { return saying(version, 0) }

func sum(text string) string {
	digest := sha256.Sum256([]byte(text))
	return hex.EncodeToString(digest[:])
}

func newFakeOTA(t *testing.T) (*fakeOTA, home) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	held := releaseKey
	releaseKey = base64.StdEncoding.EncodeToString(public)
	f := &fakeOTA{t: t, signer: private, files: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, ok := strings.CutPrefix(r.URL.Path, "/v1/ota/files/"); ok {
			f.fetched.Add(1)
			fmt.Fprint(w, f.files[name])
			return
		}
		etag := `"` + sum(string(f.manifest)) + `"`
		if w.Header().Set("ETag", etag); r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write(f.manifest)
	}))
	t.Cleanup(func() { f.Close(); releaseKey = held })
	h := home{t.TempDir()}
	if err := writeFile(h.program(), []byte(program("1")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(h.settings(), settings{Server: "http://unused.test", Updates: f.URL, AutoUpdate: true}); err != nil {
		t.Fatal(err)
	}
	return f, h
}

func (f *fakeOTA) publish(sequence uint64, version, body string, change func(map[string]any)) {
	f.t.Helper()
	f.files[sum(body)] = body
	manifest := map[string]any{"schema": "ThegramOTA/1", "platform": "cli", "channel": "stable", "sequence": sequence, "version": version,
		"files": map[string]any{target(): map[string]any{"sha256": sum(body), "size": len(body)}}}
	if change != nil {
		change(manifest)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		f.t.Fatal(err)
	}
	f.manifest, _ = json.Marshal(map[string]any{"manifest": raw, "signature": ed25519.Sign(f.signer, raw)})
}

func (h home) installedProgram(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(h.program())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestASignedReleaseReplacesTheProgramOnce(t *testing.T) {
	f, h := newFakeOTA(t)
	f.publish(5, "2", program("2"), nil)
	if got, err := h.update(t.Context()); err != nil || got != "2" || h.installedProgram(t) != program("2") {
		t.Fatalf("%q %v", got, err)
	}
	if got, err := h.update(t.Context()); err != nil || got != "" || f.fetched.Load() != 1 {
		t.Fatalf("again: %q %v, %d downloads", got, err, f.fetched.Load())
	}
	f.publish(4, "older", program("older"), nil)
	if got, err := h.update(t.Context()); err != nil || got != "" || h.installedProgram(t) != program("2") {
		t.Fatalf("an older release was taken: %q %v", got, err)
	}
	left, _ := filepath.Glob(filepath.Join(h.dir, "bin", ".thegram-*"))
	if len(left) != 0 || exists(h.lock()) {
		t.Fatalf("left behind: %v", left)
	}
}

func TestAFreshInstallDoesNotDownloadItself(t *testing.T) {
	f, h := newFakeOTA(t)
	f.publish(9, "1", program("1"), nil)
	if got, err := h.update(t.Context()); err != nil || got != "" || f.fetched.Load() != 0 {
		t.Fatalf("%q %v, %d downloads", got, err, f.fetched.Load())
	}
	var state updateState
	if err := readJSON(h.updates(), &state); err != nil || state.Sequence != 9 {
		t.Fatalf("%+v %v", state, err)
	}
}

func TestAnOlderProgramPutBackIsUpdatedAgain(t *testing.T) {
	f, h := newFakeOTA(t)
	f.publish(2, "2", program("2"), nil)
	if _, err := h.update(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(h.program(), []byte(program("1")), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := h.update(t.Context()); err != nil || got != "2" || h.installedProgram(t) != program("2") {
		t.Fatalf("%q %v", got, err)
	}
}

func TestABadReleaseLeavesTheProgram(t *testing.T) {
	cases := map[string]func(f *fakeOTA){
		"signed by another key": func(f *fakeOTA) {
			_, f.signer, _ = ed25519.GenerateKey(nil)
			f.publish(2, "2", program("2"), nil)
		},
		"changed after signing": func(f *fakeOTA) {
			f.publish(2, "2", program("2"), nil)
			f.files[sum(program("2"))] = program("3")
		},
		"longer than signed": func(f *fakeOTA) {
			f.publish(2, "2", program("2"), nil)
			f.files[sum(program("2"))] = program("2") + "more"
		},
		"does not start":       func(f *fakeOTA) { f.publish(2, "2", saying("", 3), nil) },
		"says another version": func(f *fakeOTA) { f.publish(2, "2", program("7"), nil) },
		"made for the apps":    func(f *fakeOTA) { f.publish(2, "2", program("2"), func(m map[string]any) { m["platform"] = "mac" }) },
		"on another channel":   func(f *fakeOTA) { f.publish(2, "2", program("2"), func(m map[string]any) { m["channel"] = "beta" }) },
		"without this system": func(f *fakeOTA) {
			f.publish(2, "2", program("2"), func(m map[string]any) { m["files"] = map[string]any{} })
		},
		"not an answer of ours": func(f *fakeOTA) { f.manifest = []byte("<html>") },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			f, h := newFakeOTA(t)
			spoil(f)
			if got, err := h.update(t.Context()); err == nil || got != "" || h.installedProgram(t) != program("1") {
				t.Fatalf("%q %v", got, err)
			}
			var state updateState
			if err := readJSON(h.updates(), &state); err != nil || state.Sequence != 0 || state.Problem == "" {
				t.Fatalf("%+v %v", state, err)
			}
			f.signer = resign(t)
			f.publish(3, "4", program("4"), nil)
			if got, err := h.update(t.Context()); err != nil || got != "4" {
				t.Fatalf("the next good release: %q %v", got, err)
			}
		})
	}
}

func resign(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	releaseKey = base64.StdEncoding.EncodeToString(public)
	return private
}

func TestOneUpdateAtATime(t *testing.T) {
	f, h := newFakeOTA(t)
	f.publish(2, "2", program("2"), nil)
	unlock, err := h.lockUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.update(t.Context()); err == nil || got != "" {
		t.Fatalf("beside another: %q %v", got, err)
	}
	old := time.Now().Add(-lockLimit - time.Minute)
	if err := os.Chtimes(h.lock(), old, old); err != nil {
		t.Fatal(err)
	}
	if got, err := h.update(t.Context()); err != nil || got != "2" {
		t.Fatalf("after a crash left the lock: %q %v", got, err)
	}
	unlock()
}
