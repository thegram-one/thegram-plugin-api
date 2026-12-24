package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const extensionHost = `
import { pathToFileURL } from "node:url"
const { default: extension } = await import(pathToFileURL(process.argv[1]))
const handlers = {}
extension({ on: (name, handler) => (handlers[name] = handler), sendMessage() {} })
console.log(JSON.stringify(await handlers.session_stop({}, { cwd: "/work/shop" })))
`

func TestAnAgentEndsAsSoonAsItsStopIsAnswered(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node.js")
	}
	if can, _ := exec.Command(node, "-p", "process.features.typescript").Output(); strings.TrimSpace(string(can)) != "strip" {
		t.Skip("this Node.js runs no TypeScript")
	}
	h, environment, _ := hookedHome(t)
	path := filepath.Join(t.TempDir(), extensionFileName)
	if err := h.putSource(path, strings.Replace(extensionSource, `"__THEGRAM_AGENT__"`, `"omp"`, 1)); err != nil {
		t.Fatal(err)
	}
	host := exec.Command(node, "--input-type=module", "-e", extensionHost, path)
	host.Env, host.Stderr = environment, os.Stderr
	began := time.Now()
	said, err := host.Output()
	if err != nil || !strings.Contains(string(said), `{"continue":true,"additionalContext":"This session still holds work in Thegram:`) {
		t.Fatalf("%v: %s", err, said)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("the agent was held for %v after its stop was answered", took)
	}
}
