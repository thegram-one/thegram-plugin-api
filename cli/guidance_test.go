package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const extensionTalk = `
import { pathToFileURL } from "node:url"
const { default: extension } = await import(pathToFileURL(process.argv[1]))
const handlers = {}
extension({ on: (name, handler) => (handlers[name] = handler), sendMessage() {} })
const ask = (id, kind) => handlers.before_agent_start({}, { agent: { kind }, sessionManager: { getSessionId: () => id } })?.message?.content ?? "-"
const said = [ask("a", "sub"), ask("a"), ask("a")]
handlers.session_compact({}, {})
said.push(ask("a"), ask("a"), ask("b"))
console.log(JSON.stringify(said))
`

const opencodeTalk = `
import { pathToFileURL } from "node:url"
const { default: plugin } = await import(pathToFileURL(process.argv[1]))
const parent = (id) => (id === "sub" ? "a" : undefined)
const said = []
const older = plugin.server({ client: { session: { get: async ({ path }) => ({ data: { parentID: parent(path.id) } }) } } })
for (const sessionID of ["sub", "a", "a"]) {
  const system = []
  await older["experimental.chat.system.transform"]({ sessionID }, { system })
  said.push(system.join() || "-")
}
let hook
const stop = plugin.setup({
  event: { subscribe: async function* () {} },
  session: { get: async ({ sessionID }) => ({ parentID: parent(sessionID) }), hook: async (name, callback) => name === "context" && (hook = callback) },
})
for (const sessionID of ["sub", "a", "a"]) {
  const system = []
  await hook({ sessionID, system })
  said.push(system.map((part) => part.type === "text" && part.text).join() || "-")
}
stop()
console.log(JSON.stringify(said))
`

const hermesTalk = `
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("thegram", sys.argv[1])
plugin = importlib.util.module_from_spec(spec)
spec.loader.exec_module(plugin)
hooks = {}
plugin.register(type("Context", (), {"register_hook": staticmethod(hooks.__setitem__)}))
ask = lambda **about: (hooks["pre_llm_call"](session_id="a", **about) or {}).get("context", "-")
print(json.dumps([ask(is_first_turn=True, parent_session_id="b"), ask(is_first_turn=True, parent_session_id=""), ask(is_first_turn=False, parent_session_id="")]))
`

func TestEachAgentIsToldHowToWorkAndItsSubagentsAreNot(t *testing.T) {
	const told, not = true, false
	node := []string{"node", "--input-type=module", "-e"}
	cases := map[string]struct {
		file, source, script string
		run                  []string
		want                 []bool
	}{
		"OMP and Pi": {extensionFileName, extensionSource, extensionTalk, node, []bool{not, told, not, told, not, told}},
		"OpenCode":   {"thegram-cli.mjs", opencodeSource, opencodeTalk, node, []bool{not, told, told, not, told, told}},
		"Hermes":     {"thegram.py", hermesSource, hermesTalk, []string{"python3", "-c"}, []bool{not, told, not}},
	}
	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath(each.run[0]); err != nil {
				t.Skip(err)
			}
			if each.file == extensionFileName {
				if can, _ := exec.Command("node", "-p", "process.features.typescript").Output(); strings.TrimSpace(string(can)) != "strip" {
					t.Skip("this Node.js runs no TypeScript")
				}
			}
			h, path := home{t.TempDir()}, filepath.Join(t.TempDir(), each.file)
			if err := h.putSource(path, each.source); err != nil {
				t.Fatal(err)
			}
			host := exec.Command(each.run[0], append(each.run[1:len(each.run):len(each.run)], each.script, path)...)
			host.Stderr = os.Stderr
			raw, err := host.Output()
			if err != nil {
				t.Fatal(err)
			}
			want := make([]string, len(each.want))
			for at, hears := range each.want {
				if want[at] = `"-"`; hears {
					want[at] = string(quoted(guidance))
				}
			}
			unescape := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&", " ", "")
			if got, whole := unescape.Replace(strings.TrimSpace(string(raw))), unescape.Replace("["+strings.Join(want, ",")+"]"); got != whole {
				t.Errorf("heard %s\nwant  %s", got, whole)
			}
		})
	}
}
