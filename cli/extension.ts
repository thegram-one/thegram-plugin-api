import { spawn, type ChildProcess } from "node:child_process"
import { createInterface } from "node:readline"

type Held = { ref: string; title: string }
type Happening = { hook_event_name: string; cwd?: string; tool_name?: string; agent_id?: string; agent_type?: string }
type Heard = { toolName?: string; willContinue?: boolean }
type Context = { cwd?: string; agent?: { kind?: string }; agentKind?: string }
type Handler = (heard: Heard | undefined, ctx: Context | undefined) => unknown
type Host = {
  on(name: string, handler: Handler): void
  events?: { on(name: string, handler: (heard: unknown) => void): unknown }
}
type Watch = { child?: ChildProcess; startedAt: number; last: number; asked: ((held: Held[]) => void)[] }

const program = "__THEGRAM_PROGRAM__"
const agent: string = "__THEGRAM_AGENT__"
const answerLimit = 6000
const restartGap = 60_000
const key = Symbol.for("thegram-cli.watch")
const shared = globalThis as { [key]?: Watch }
const watch = (shared[key] ??= { startedAt: 0, last: 0, asked: [] })

function heldIn(said: string): Held[] {
  try {
    const answer: unknown = JSON.parse(said)
    if (!answer || typeof answer !== "object" || !("held" in answer) || !Array.isArray(answer.held)) return []
    return answer.held.filter((each) => typeof each?.ref === "string" && typeof each?.title === "string")
  } catch {
    return []
  }
}

function running(): ChildProcess | undefined {
  if (watch.child || Date.now() - watch.startedAt < restartGap) return watch.child
  watch.startedAt = Date.now()
  const child = spawn(program, ["watch", agent], { stdio: ["pipe", "pipe", "ignore"] })
  const gone = () => {
    if (watch.child === child) watch.child = undefined
    for (const answer of watch.asked.splice(0)) answer([])
  }
  child.on("error", gone)
  child.on("exit", gone)
  child.stdin.on("error", gone)
  createInterface({ input: child.stdout }).on("line", (line) => watch.asked.shift()?.(heldIn(line)))
  for (const each of [child, child.stdin, child.stdout]) if ("unref" in each && typeof each.unref === "function") each.unref()
  return (watch.child = child)
}

function tell(happening: Happening): void {
  watch.last = Math.max(watch.last + 1, Date.now() * 1000)
  running()?.stdin?.write(JSON.stringify({ at: watch.last, ...happening }) + "\n")
}

function ask(happening: Happening): Promise<Held[]> {
  const { promise, resolve } = Promise.withResolvers<Held[]>()
  if (!running()) return Promise.resolve([])
  watch.asked.push(resolve)
  setTimeout(() => resolve([]), answerLimit)
  tell(happening)
  return promise
}

export default function (pi: Host) {
  const main = (name: string, handle: Handler) =>
    pi.on(name, (heard, ctx) => ((ctx?.agent?.kind ?? ctx?.agentKind) === "sub" ? undefined : handle(heard, ctx)))
  const pass = (name: string, event: string) =>
    main(name, (heard, ctx) => tell({ hook_event_name: event, cwd: ctx?.cwd, tool_name: heard?.toolName }))

  pass("session_start", "SessionStart")
  pass("agent_start", "UserPromptSubmit")
  pass("tool_execution_start", "PreToolUse")
  pass("tool_execution_end", "PostToolUse")
  main("agent_end", (heard, ctx) => {
    if (heard?.willContinue !== true) tell({ hook_event_name: "Interrupt", cwd: ctx?.cwd })
  })
  if (agent !== "omp") return

  pass("tool_approval_requested", "PermissionRequest")
  pass("tool_approval_resolved", "PreToolUse")
  main("session_stop", async (_heard, ctx) => {
    const held = await ask({ hook_event_name: "Stop", cwd: ctx?.cwd })
    if (held.length === 0) return undefined
    const tasks = held.map((each) => `- ${each.title} (${each.ref})`).join("\n")
    return { continue: true, additionalContext: "__THEGRAM_REMINDER__".replace("{tasks}", () => tasks) }
  })
  pi.events?.on("task:subagent:lifecycle", (heard) => {
    if (!heard || typeof heard !== "object" || !("id" in heard) || typeof heard.id !== "string") return
    const started = "status" in heard && heard.status === "started"
    const kind = "agent" in heard && typeof heard.agent === "string" ? heard.agent : undefined
    tell({ hook_event_name: started ? "SubagentStart" : "SubagentStop", agent_id: heard.id, agent_type: kind })
  })
}
