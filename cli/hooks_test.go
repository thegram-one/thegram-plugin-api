package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHooksJoinTheOnesAlreadyThereAndLeaveNoTrace(t *testing.T) {
	h := home{"/u/.thegram"}
	ours := `{
        "hooks": [
          {
            "type": "command",
            "command": ` + string(quoted(h.hookCommand())) + `,
            "async": true,
            "timeout": 3
          }
        ]
      }`
	other := `{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine"}]}`
	cases := map[string]struct{ held, hooked string }{
		"none yet": {
			"{\n  \"theme\": \"x\"\n}\n",
			"{\n  \"theme\": \"x\",\n  \"hooks\": {\n    \"PreToolUse\": [\n      " + ours + "\n    ]\n  }\n}\n",
		},
		"beside another tool's": {
			"{\n  \"hooks\": {\n    \"PreToolUse\": [\n      " + other + "\n    ],\n    \"Notification\": []\n  }\n}\n",
			"{\n  \"hooks\": {\n    \"PreToolUse\": [\n      " + other + ",\n      " + ours + "\n    ],\n    \"Notification\": []\n  }\n}\n",
		},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(each.held), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := h.putHooks(path, []string{"PreToolUse"}, steering{}); err != nil {
					t.Fatal(err)
				}
				if got, _ := os.ReadFile(path); string(got) != each.hooked {
					t.Fatalf("hooked:\n%s\nwant:\n%s", got, each.hooked)
				}
			}
			if err := h.dropHooks(path); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != each.held {
				t.Fatalf("removed:\n%s\nwant:\n%s", got, each.held)
			}
		})
	}
}

func TestHooksKeepTheirPlaceAndEventsNoLongerWantedGo(t *testing.T) {
	h := home{"/u/.thegram"}
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := h.putHooks(path, []string{"Stop", "Interrupt"}, steering{wakes: true}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	added := strings.Replace(string(raw), "\n    ]", ",\n      {\"hooks\": [{\"type\": \"command\", \"command\": \"later\"}]}\n    ]", 1)
	if err := os.WriteFile(path, []byte(added), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.putHooks(path, []string{"Stop"}, steering{}); err != nil {
		t.Fatal(err)
	}
	var held struct {
		Hooks map[string][]hookGroup `json:"hooks"`
	}
	if err := readJSON(path, &held); err != nil {
		t.Fatal(err)
	}
	stop := held.Hooks["Stop"]
	if strings.Contains(string(raw), h.wakeCommand()) == false || strings.Contains(string(raw), `"asyncRewake": true`) == false {
		t.Errorf("no wake: %s", raw)
	}
	if len(held.Hooks) != 1 || len(stop[0].Hooks) != 1 || len(stop) != 2 || stop[0].Hooks[0].Command != h.hookCommand() || stop[0].Hooks[0].Async || stop[1].Hooks[0].Command != "later" {
		t.Errorf("%+v", held.Hooks)
	}
}

func TestAnAgentThatCanBeSteeredWaitsForTheHookBeforeACall(t *testing.T) {
	h := home{"/u/.thegram"}
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, holds := range []bool{false, true, false} {
		if err := h.putHooks(path, []string{"PreToolUse", batchEvent}, steering{holds: holds}); err != nil {
			t.Fatal(err)
		}
		var held struct {
			Hooks map[string][]hookGroup `json:"hooks"`
		}
		if err := readJSON(path, &held); err != nil {
			t.Fatal(err)
		}
		before, after := held.Hooks["PreToolUse"], held.Hooks[batchEvent]
		if len(before) != 1 || before[0].Hooks[0].Async == holds || (before[0].Hooks[0].Command == h.holdCommand()) != holds || after[0].Hooks[0].Async {
			t.Errorf("holds %v: %+v", holds, held.Hooks)
		}
	}
	if err := h.dropHooks(path); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "thegram") {
		t.Errorf("left behind: %s", raw)
	}
}

func TestExtensionsKnowWhereTheProgramListens(t *testing.T) {
	h := home{`/u/a "b"/.thegram`}
	for source, want := range map[string]string{extensionSource: "program = " + string(quoted(h.program())), opencodeSource: "sockets = " + string(quoted(h.sockets()))} {
		path := filepath.Join(t.TempDir(), "extensions", "x")
		if err := h.putSource(path, source); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(path)
		if left := strings.ReplaceAll(string(raw), `"__THEGRAM_AGENT__"`, ""); strings.Contains(left, "__THEGRAM") || !strings.Contains(left, want) {
			t.Errorf("%s", raw)
		}
	}
}

func TestTheMemoryWorkCodexDoesByItselfIsNotShown(t *testing.T) {
	t.Setenv("CODEX_HOME", "/u/.codex")
	for dir, own := range map[string]bool{"/u/.codex/memories": true, "/u/.codex/memories/x": true, "/u/.codex": false, "/work/memories": false, "": false} {
		if ownChore(dir) != own {
			t.Errorf("%q", dir)
		}
	}
	var out strings.Builder
	home{t.TempDir()}.hook(strings.NewReader(`{"hook_event_name":"SessionStart","cwd":"/u/.codex/memories"}`), &out, false)
	if out.Len() > 0 {
		t.Error(out.String())
	}
}

func TestOnlyEarlierThegramInstallsAreTidied(t *testing.T) {
	for source, earlier := range map[string]bool{
		"thegram-one/thegram-plugin-api":                          true,
		"https://github.com/thegram-one/thegram-plugin-codex.git": true,
		"git@github.com:clab-one/thegram-memory.git":              true,
		"github:thegram-one/thegram-mcp":                          true,
		"anthropics/claude-plugins-official":                      false,
		"someone/thegram-plugin":                                  false,
		"":                                                        false,
	} {
		if earlierSource.MatchString(source) != earlier {
			t.Errorf("%q", source)
		}
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := opencodePath()
	for held, want := range map[string]string{
		"{\n  \"plugins\": [\n    \"github:thegram-one/thegram-mcp\"\n  ],\n  \"mcp\": {}\n}\n": "{\n  \"mcp\": {}\n}\n",
		"{\"plugin\": [\"mine\", \"github:thegram-one/thegram-mcp\"]}\n":                        "{\"plugin\": [\"mine\"]}\n",
		"{\"plugins\": [\"mine\"]}\n": "{\"plugins\": [\"mine\"]}\n",
	} {
		if err := writeFile(path, []byte(held), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := opencodeTidy(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s became %s", held, got)
		}
	}
}

func TestTheReportCarriesNothingButWhatIsListed(t *testing.T) {
	raw, err := json.Marshal(report{State: working, What: "edit", Place: "shop", Helpers: []helper{{"1", "explorer", working, "read"}}})
	if want := `{"state":"working","what":"edit","place":"shop","helpers":[{"id":"1","name":"explorer","state":"working","what":"read"}]}`; err != nil || string(raw) != want {
		t.Errorf("%s", raw)
	}
}
