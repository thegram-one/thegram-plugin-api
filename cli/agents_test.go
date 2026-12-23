package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tailscale/hujson"
)

func TestOnlyOurEntryOfAConfigChanges(t *testing.T) {
	value := map[string]string{"command": "x"}
	cases := map[string]struct{ held, connected, removed string }{
		"tabs, comments and odd spacing": {
			"{\n\t// mine\n\t\"mcpServers\": {\n\t\t\"a\":   {\"url\":  \"u\"}\n\t}\n}\n",
			"{\n\t// mine\n\t\"mcpServers\": {\n\t\t\"a\":   {\"url\":  \"u\"},\n\t\t\"thegram\": {\n\t\t\t\"command\": \"x\"\n\t\t}\n\t}\n}\n",
			"{\n\t// mine\n\t\"mcpServers\": {\n\t\t\"a\":   {\"url\":  \"u\"}\n\t}\n}\n",
		},
		"a trailing comma": {
			"{\n  \"mcpServers\": {\n    \"a\": {}, // last\n  },\n}\n",
			"{\n  \"mcpServers\": {\n    \"a\": {},\n    \"thegram\": {\n      \"command\": \"x\"\n    }, // last\n  },\n}\n",
			"{\n  \"mcpServers\": {\n    \"a\": {}, // last\n  },\n}\n",
		},
		"a note above the earlier entry": {
			"{\n  \"mcpServers\": {\n    \"a\": {},\n    // keep\n    \"thegram\": {}\n  }\n}\n",
			"{\n  \"mcpServers\": {\n    \"a\": {},\n    // keep\n    \"thegram\": {\n      \"command\": \"x\"\n    }\n  }\n}\n",
			"{\n  \"mcpServers\": {\n    \"a\": {}\n    // keep\n  }\n}\n",
		},
		"no servers yet": {
			"{\n  \"theme\": \"x\"\n}\n",
			"{\n  \"theme\": \"x\",\n  \"mcpServers\": {\n    \"thegram\": {\n      \"command\": \"x\"\n    }\n  }\n}\n",
			"{\n  \"theme\": \"x\",\n  \"mcpServers\": {\n  }\n}\n",
		},
		"empty": {
			"{}\n",
			"{\n  \"mcpServers\": {\n    \"thegram\": {\n      \"command\": \"x\"\n    }\n  }\n}\n",
			"{\n  \"mcpServers\": {\n  }\n}\n",
		},
		"an earlier entry in the middle": {
			"{\n  \"mcpServers\": {\n    \"thegram\": { \"url\": \"old\" },\n    \"b\": {}\n  }\n}\n",
			"{\n  \"mcpServers\": {\n    \"thegram\": {\n      \"command\": \"x\"\n    },\n    \"b\": {}\n  }\n}\n",
			"{\n  \"mcpServers\": {\n    \"b\": {}\n  }\n}\n",
		},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mcp.json")
			if err := os.WriteFile(path, []byte(each.held), 0o640); err != nil {
				t.Fatal(err)
			}
			put := func(document *hujson.Value, indent string) error {
				return putMember(document, indent, 1, value, "mcpServers", serverName)
			}
			for range 2 {
				if err := editJSON(path, put); err != nil {
					t.Fatal(err)
				}
				if got, _ := os.ReadFile(path); string(got) != each.connected {
					t.Fatalf("connected:\n%s\nwant:\n%s", got, each.connected)
				}
			}
			if err := dropMember(path, "mcpServers", serverName); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != each.removed {
				t.Fatalf("removed:\n%s\nwant:\n%s", got, each.removed)
			}
			if held, _ := os.Stat(path); held.Mode().Perm() != 0o640 {
				t.Fatalf("mode %v", held.Mode())
			}
		})
	}
}

func TestABrokenConfigIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	for _, held := range []string{"{ \"mcpServers\": ", "[]", "{\"mcpServers\": 3}"} {
		if err := os.WriteFile(path, []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		err := editJSON(path, func(document *hujson.Value, indent string) error {
			return putMember(document, indent, 1, 1, "mcpServers", serverName)
		})
		if got, _ := os.ReadFile(path); err == nil || string(got) != held {
			t.Fatalf("%q became %q (%v)", held, got, err)
		}
	}
}

func TestHowAnEntryIsConnected(t *testing.T) {
	h := home{"/u/.thegram"}
	for raw, want := range map[string]link{
		`{"command":"/u/.thegram/bin/thegram","args":["mcp","claude"]}`:                    linked,
		`{"command":["/u/.thegram/bin/thegram","mcp","opencode"]}`:                         linked,
		`{"url":"https://vault.thegram.one/mcp","headers":{"authorization":"Bearer tgk"}}`: linkedByKey,
		`{"url":"https://vault.thegram.one/mcp"}`:                                          linkedByOAuth,
		`{"command":"npx","args":["mcp-remote","https://vault.thegram.one/mcp"],"env":{}}`: linkedByKey,
	} {
		var held entry
		if err := json.Unmarshal([]byte(raw), &held); err != nil {
			t.Fatal(err)
		}
		if got := held.link(h); got != want {
			t.Errorf("%s: %d, want %d", raw, got, want)
		}
	}
	if (*entry)(nil).link(h) != unlinked {
		t.Error("no entry is a connection")
	}
}

func TestSignInConnectionsAreReplacedOnlyWhenNamed(t *testing.T) {
	present := []found{{agent: agents[0], link: linkedByOAuth}, {agent: agents[1], link: unlinked}, {agent: agents[2], link: linkedByKey}}
	if got, err := named("all", present); err != nil || len(got) != 2 || got[0] != "codex" || got[1] != "omp" {
		t.Errorf("all: %v %v", got, err)
	}
	if got, err := named("codex,claude", present); err != nil || len(got) != 2 || got[1] != "claude" {
		t.Errorf("named: %v %v", got, err)
	}
	present[1].err = os.ErrPermission
	for _, list := range []string{"codex", "hermes", ""} {
		if got, err := named(list, present); err == nil {
			t.Errorf("%q chose %v", list, got)
		}
	}
	if got := pluginLink([]plugin{{ID: keyPlugin, Enabled: true}, {ID: "thegram-cloud@thegram-cloud", Enabled: true}}); got != linkedByOAuth {
		t.Errorf("both plugins: %d", got)
	}
	if got := pluginLink([]plugin{{PluginID: "thegram-cloud@thegram-cloud"}}); got != unlinked {
		t.Errorf("a disabled plugin: %d", got)
	}
}

func TestAnAgentIsFoundInsideItsDesktopApp(t *testing.T) {
	user, bare := t.TempDir(), t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("PATH", bare)
	put := func(said string, age time.Duration, parts ...string) {
		t.Helper()
		path := filepath.Join(append([]string{user}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+said+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if at := time.Now().Add(-age); os.Chtimes(path, at, at) != nil {
			t.Fatal("time not set")
		}
	}
	if reach("claude") {
		t.Fatal("found where nothing is installed")
	}
	versions := []string{"Library", "Application Support", "Claude", "claude-code"}
	program := []string{"claude.app", "Contents", "MacOS", "claude"}
	put("old", time.Hour, append(append(versions[:4:4], "2.1.99", "a1"), program...)...)
	put("new", time.Minute, append(append(versions[:4:4], "2.1.345", "b2"), program...)...)
	if !reach("claude") {
		t.Fatal("the program inside the desktop app was not found")
	}
	if said, err := run("", "claude"); err != nil || said != "new\n" {
		t.Fatalf("ran %q (%v)", said, err)
	}
	own := filepath.Join(bare, "claude")
	if err := os.WriteFile(own, []byte("#!/bin/sh\necho own\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if said, err := run("", "claude"); !reach("claude") || err != nil || said != "own\n" {
		t.Fatalf("the installed command does not come first: %q (%v)", said, err)
	}
}
