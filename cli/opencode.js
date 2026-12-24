import { readdirSync } from "node:fs"
import { connect } from "node:net"
import { join } from "node:path"

const sockets = "__THEGRAM_SOCKETS__"
const guidance = "__THEGRAM_GUIDANCE__"
const events = {
  "session.execution.started": "UserPromptSubmit",
  "session.execution.succeeded": "Interrupt",
  "session.execution.failed": "Interrupt",
  "session.execution.interrupted": "Interrupt",
  "permission.asked": "PermissionRequest",
  "permission.replied": "PostToolUse",
  "question.asked": "PermissionRequest",
  "question.replied": "PostToolUse",
  "question.rejected": "PostToolUse",
}
const statuses = { busy: "UserPromptSubmit", retry: "UserPromptSubmit", idle: "Interrupt" }
let last = 0

function hear(type, about, cwd) {
  const event = type === "session.status" ? statuses[about?.status?.type] : events[type]
  if (!event) return
  last = Math.max(last + 1, Date.now() * 1000)
  const line = JSON.stringify({ at: last, hook_event_name: event, session_id: about?.sessionID, cwd }) + "\n"
  let names = []
  try {
    names = readdirSync(sockets).filter((name) => name.startsWith(`${process.pid}-`))
  } catch {}
  for (const name of names) {
    const connection = connect(join(sockets, name))
    connection.on("error", () => {})
    connection.end(line)
    connection.resume()
    connection.unref()
  }
}

function remembered(ask) {
  const known = new Map()
  return (id) => {
    if (!known.has(id)) known.set(id, ask(id).catch(() => false))
    return known.get(id)
  }
}

export default {
  id: "thegram-cli",
  server(input) {
    const helps = remembered(async (id) => Boolean((await input.client.session.get({ path: { id } })).data?.parentID))
    return {
      event: async ({ event }) => hear(event.type, event.properties, input?.directory),
      "experimental.chat.system.transform": async ({ sessionID }, { system }) => {
        if (sessionID && !(await helps(sessionID))) system.push(guidance)
      },
    }
  },
  setup(ctx) {
    const here = ctx.location?.directory
    const own = new Set()
    const helps = remembered(async (sessionID) => Boolean((await ctx.session.get({ sessionID })).parentID))
    void ctx.session.hook("context", async (request) => {
      if (!(await helps(request.sessionID))) request.system.push({ type: "text", text: guidance })
    })
    const controller = new AbortController()
    void (async () => {
      for await (const event of ctx.event.subscribe({ signal: controller.signal })) {
        const session = event.data?.sessionID
        if (session && event.location?.directory === here) own.add(session)
        if (own.has(session)) hear(event.type, event.data, here)
      }
    })().catch(() => {})
    return () => controller.abort()
  },
}
