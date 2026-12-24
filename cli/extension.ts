import { spawn, type ChildProcess } from "node:child_process"
import { createInterface } from "node:readline"

type Happening = { hook_event_name: string; cwd?: string; tool_name?: string; agent_id?: string; agent_type?: string }
type Heard = { toolName?: string; willContinue?: boolean }
type Context = { cwd?: string; agent?: { kind?: string }; agentKind?: string; sessionManager?: { getSessionId?(): string } }
type Handler = (heard: Heard | undefined, ctx: Context | undefined) => unknown
type Message = { customType: string; content: string; display: boolean }
type Host = {
  on(name: string, handler: Handler): void
  sendMessage(message: Message, options: { deliverAs: string; triggerTurn: boolean }): void
  events?: { on(name: string, handler: (heard: unknown) => void): unknown }
}
type Watch = { child?: ChildProcess; startedAt: number; last: number; asked: ((say: string) => void)[]; speak?: (say: string) => void }

const program = "__THEGRAM_PROGRAM__"
const agent: string = "__THEGRAM_AGENT__"
const guidance = "__THEGRAM_GUIDANCE__"
const answerLimit = 6000
const restartGap = 60_000
const key = Symbol.for("thegram-cli.watch")
const shared = globalThis as { [key]?: Watch }
const watch = (shared[key] ??= { startedAt: 0, last: 0, asked: [] })

function hear(line: string): void {
  let said: { mine?: unknown; say?: unknown } | null
  try {
    said = JSON.parse(line)
  } catch {
    return
  }
  const say = typeof said?.say === "string" ? said.say : ""
  if (said?.mine === true) watch.asked.shift()?.(say)
  else if (say) watch.speak?.(say)
}

function running(): ChildProcess | undefined {
  if (watch.child || Date.now() - watch.startedAt < restartGap) return watch.child
  watch.startedAt = Date.now()
  const child = spawn(program, ["watch", agent, "talk"], { stdio: ["pipe", "pipe", "ignore"] })
  const gone = () => {
    if (watch.child === child) watch.child = undefined
    for (const answer of watch.asked.splice(0)) answer("")
  }
  child.on("error", gone)
  child.on("exit", gone)
  child.stdin.on("error", gone)
  createInterface({ input: child.stdout }).on("line", hear)
  for (const each of [child, child.stdin, child.stdout]) if ("unref" in each && typeof each.unref === "function") each.unref()
  return (watch.child = child)
}

function tell(happening: Happening): void {
  watch.last = Math.max(watch.last + 1, Date.now() * 1000)
  running()?.stdin?.write(JSON.stringify({ at: watch.last, ...happening }) + "\n")
}

function ask(happening: Happening): Promise<string> {
  const { promise, resolve } = Promise.withResolvers<string>()
  if (!running()) return Promise.resolve("")
  watch.asked.push(resolve)
  setTimeout(() => resolve(""), answerLimit)
  tell(happening)
  return promise
}

export default function (pi: Host) {
  const main = (name: string, handle: Handler) =>
    pi.on(name, (heard, ctx) => {
      if ((ctx?.agent?.kind ?? ctx?.agentKind) === "sub") return undefined
      watch.speak = (say) =>
        pi.sendMessage({ customType: "thegram", content: say, display: true }, { deliverAs: agent === "omp" ? "aside" : "steer", triggerTurn: true })
      return handle(heard, ctx)
    })
  const pass = (name: string, event: string) =>
    main(name, (heard, ctx) => tell({ hook_event_name: event, cwd: ctx?.cwd, tool_name: heard?.toolName }))

  let guided: string | undefined
  main("before_agent_start", (_heard, ctx) => {
    const conversation = ctx?.sessionManager?.getSessionId?.() ?? ""
    if (guided === conversation) return undefined
    guided = conversation
    return { message: { customType: "thegram", content: guidance, display: false } }
  })
  main("session_compact", () => {
    guided = undefined
  })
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
    const say = await ask({ hook_event_name: "Stop", cwd: ctx?.cwd })
    return say ? { continue: true, additionalContext: say } : undefined
  })
  pi.events?.on("task:subagent:lifecycle", (heard) => {
    if (!heard || typeof heard !== "object" || !("id" in heard) || typeof heard.id !== "string") return
    const started = "status" in heard && heard.status === "started"
    const kind = "agent" in heard && typeof heard.agent === "string" ? heard.agent : undefined
    tell({ hook_event_name: started ? "SubagentStart" : "SubagentStop", agent_id: heard.id, agent_type: kind })
  })
}
