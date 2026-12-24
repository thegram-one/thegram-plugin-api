package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const wellShaped = "tgk_0123456789abcdef0123456789abcdef_0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func acceptingServer(t *testing.T) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+wellShaped {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25"}}`)
	}))
	t.Cleanup(server.Close)
	return server
}

func agentsShell(t *testing.T, present ...string) (h home, omp string, thegram func(key string, args ...string) (string, error)) {
	t.Helper()
	server := acceptingServer(t)
	user, bin := t.TempDir(), t.TempDir()
	for _, name := range present {
		if err := os.WriteFile(filepath.Join(bin, name+filepath.Ext(programName)), []byte(saying("{}", 0)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h = home{filepath.Join(user, ".thegram")}
	return h, filepath.Join(user, ".omp", "agent", "mcp.json"), func(key string, args ...string) (string, error) {
		command := exec.Command(own, args...)
		if len(args) > 0 && args[0] == "setup" {
			command.Args = append(command.Args, "--server", server.URL, "--updates", "http://unused.test")
		}
		command.Env = append(livingIn(user), "THEGRAM_TEST_PROGRAM=1", "THEGRAM_HOME="+h.dir, "THEGRAM_API_KEY="+key, "PATH="+bin, "LC_ALL=en_US.UTF-8", "SSH_CONNECTION=here", "SystemRoot="+os.Getenv("SystemRoot"))
		said, err := command.CombinedOutput()
		return string(said), err
	}
}

func holds(t *testing.T, path, text string) bool {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), text)
}

func TestSetupWithNoTerminalConnectsWhatItFindsAndKeepsAnEarlierChoice(t *testing.T) {
	h, omp, thegram := agentsShell(t, "omp", "pi")
	if said, err := thegram(wellShaped, "setup"); err != nil || !strings.Contains(said, "✓ OMP") || !strings.Contains(said, "✓ Pi") {
		t.Fatalf("%v\n%s", err, said)
	}
	held, err := h.readSettings()
	if err != nil || !held.AutoUpdate || !held.Hooks || !holds(t, omp, `"thegram"`) || !holds(t, h.key(), wellShaped) {
		t.Fatalf("%+v %v", held, err)
	}
	if said, err := thegram("", "setup", "--auto-update", "off", "--hooks", "off"); err != nil {
		t.Fatalf("a second run asks for the key again: %v\n%s", err, said)
	}
	if said, err := thegram("", "setup"); err != nil || !holds(t, omp, `"thegram"`) {
		t.Fatalf("%v\n%s", err, said)
	}
	if held, _ := h.readSettings(); held.AutoUpdate || held.Hooks {
		t.Errorf("what the person turned off came back: %+v", held)
	}
}

func TestAddingOneAgentLeavesTheOthersConnected(t *testing.T) {
	_, omp, thegram := agentsShell(t, "omp", "pi")
	if said, err := thegram(wellShaped, "setup", "--add", "omp"); err != nil || strings.Contains(said, "Pi\n  ✓") || strings.Contains(said, "✓ Pi") {
		t.Fatalf("an agent nobody named was connected: %v\n%s", err, said)
	}
	if said, err := thegram("", "setup", "--add", "pi"); err != nil || !strings.Contains(said, "✓ Pi") || !holds(t, omp, `"thegram"`) {
		t.Fatalf("%v\n%s", err, said)
	}
	if said, err := thegram("", "setup", "--add", "pi", "--agents", "omp"); err == nil {
		t.Errorf("both were taken: %s", said)
	}
	if said, err := thegram("", "setup", "--add", "hermes"); err == nil || !strings.Contains(said, "not found on this computer") {
		t.Errorf("%v\n%s", err, said)
	}
}

func TestTheInstalledProgramKnowsItsConnectionsInAHomeBehindALink(t *testing.T) {
	server, bin := acceptingServer(t), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "omp"+filepath.Ext(programName)), []byte(saying("{}", 0)), 0o700); err != nil {
		t.Fatal(err)
	}
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(user, program string, args ...string) string {
		command := exec.Command(program, args...)
		command.Env = append(livingIn(user), "THEGRAM_TEST_PROGRAM=1", "THEGRAM_API_KEY="+wellShaped, "PATH="+bin, "SystemRoot="+os.Getenv("SystemRoot"))
		said, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, said)
		}
		return string(said)
	}
	for links := range 4 {
		user := filepath.Join(t.TempDir(), "kim")
		if err := os.Mkdir(user, 0o700); err != nil {
			t.Fatal(err)
		}
		for range links {
			next := filepath.Join(t.TempDir(), "people")
			if err := os.Symlink(filepath.Dir(user), next); err != nil {
				t.Skip(err)
			}
			user = filepath.Join(next, "kim")
		}
		run(user, own, "setup", "--server", server.URL, "--updates", "http://unused.test")
		config := filepath.Join(user, ".omp", "agent", "mcp.json")
		if !holds(t, config, `"thegram"`) {
			t.Fatal("not connected")
		}
		if said := run(user, home{filepath.Join(user, ".thegram")}.program(), "uninstall"); holds(t, config, `"thegram"`) {
			t.Errorf("behind %d links a connection was left behind:\n%s", links, said)
		}
	}
}

func TestAComputerWithNoListedAgentIsToldHowToConnectItsOwn(t *testing.T) {
	h, _, thegram := agentsShell(t)
	said, err := thegram(wellShaped, "setup")
	if err != nil || !strings.Contains(said, h.program()) || !strings.Contains(said, `mcp "Agent name"`) {
		t.Fatalf("%v\n%s", err, said)
	}
}

func TestWithoutAKeyAndABrowserItSaysWhereTheKeyGoes(t *testing.T) {
	h, _, thegram := agentsShell(t, "omp")
	said, err := thegram("", "setup")
	if err == nil || !strings.Contains(said, "THEGRAM_API_KEY") || !strings.Contains(said, keysPage) || !strings.Contains(said, "Do not take the key in the chat") {
		t.Fatalf("%v\n%s", err, said)
	}
	if h.installed() {
		t.Error("something was installed without a key")
	}
}

func TestTheKeyPageGivesTheKeyOnlyToThisProgram(t *testing.T) {
	server := acceptingServer(t)
	send := func(method, page, origin, host, key string) (int, string) {
		request, err := http.NewRequest(method, page, strings.NewReader(url.Values{"key": {key}}.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		if host != "" {
			request.Host = host
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		return response.StatusCode, readAll(t, response)
	}
	key, err := keyFromBrowser(server.URL, func(page string) bool {
		go func() {
			at, _ := url.Parse(page)
			own := "http://" + at.Host
			if code, body := send(http.MethodGet, page, "", "", ""); code != 200 || !strings.Contains(body, server.URL+keysPage) || !strings.Contains(body, `type="password"`) {
				t.Errorf("%d %s", code, body)
			}
			for name, code := range map[string]int{
				"another site":  first(send(http.MethodPost, page, "https://evil.test", "", wellShaped)),
				"no origin":     first(send(http.MethodPost, page, "", "", wellShaped)),
				"a guessed way": first(send(http.MethodPost, own+"/", own, "", wellShaped)),
				"another name":  first(send(http.MethodPost, page, own, "evil.test", wellShaped)),
			} {
				if code < 400 {
					t.Errorf("%s was answered %d", name, code)
				}
			}
			for _, bad := range []string{"<b>", strings.Replace(wellShaped, "tgk_0", "tgk_1", 1)} {
				if _, body := send(http.MethodPost, page, own, "", bad); strings.Contains(body, `role="alert"></p>`) || strings.Contains(body, bad) || strings.Contains(body, "form method=\"post\" hidden") {
					t.Errorf("%q: %s", bad, body)
				}
			}
			if _, body := send(http.MethodPost, page, own, "", " "+wellShaped+"\n"); !strings.Contains(body, "form method=\"post\" hidden") || strings.Contains(body, wellShaped) {
				t.Errorf("%s", body)
			}
		}()
		return true
	})
	if err != nil || key != wellShaped {
		t.Fatalf("%q %v", key, err)
	}
	if _, err := keyFromBrowser(server.URL, func(string) bool { return false }); err != errNoBrowser {
		t.Errorf("%v", err)
	}
}

func first(code int, _ string) int { return code }
