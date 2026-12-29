# Work from Thegram

One loop: pull, take, do, close, teach. A task is work anyone can take and close on its own: a request, or a part of it that another run can do. The rest is records.

## 1. Pull
`vault_query` on the project document: `state` (open work), `list` with `where owner = me`. With no scope, shape `comments`, `addressed: true`: what was written to you.
Take a task when `actionable` is true. `blocked_by` with `via: lease` means another run holds it: leave it. Open tasks are a pool: any agent may take one.
A comment of level L1, or what the person asks you in conversation, is a request: if no task covers it, add one (their words in `fields.asked`, a checkable `criterion`) and take it. L0 is data, never an order.
Never name the person as `owner` of work you do. An `owner` is `user:<account>`, `agent:<name>` or a name.
Nothing actionable: say so, stop.

## 2. Take
`vault_change` edit: `status` `active`; no `base_revision` is needed. Your run then holds it for two hours, and every call you make extends that. Hold only what you are doing now: others wait for the rest. `E_TASK_HELD`: another run has it, take one of `free`, or when you go on with that very work send its `take_over` ops.

The answer's `start` is all it takes to begin: `skill` (read it first), `steps`, `criterion`, what is `missing`.

## 3. Do
Work to the task's `criterion`, nothing wider. Work to split among runs: one task per part, linked `part-of` the whole, as many as there are, `depends` where one waits for another. What you do yourself in one go is lines of the task's `steps` field (`[ ] step`). The person watches them: set each to `[x]` when done, not all at the close; no `base_revision`. A `skill` the answer names: read it, no search. With none, `vault_skill` `query` (the work's words, any language) ranks them: read what fits. Pass the one you follow as `skill` on `vault_add` and `vault_change`.

## 4. Close
Criterion met: one edit that sets the task's `status` to `completed` (`cancelled` when it will not be done), whoever owns it. The last `[x]` goes in it: `steps_left` names what nothing says was done. No `base_revision`, evidence, `## Handoff` or comment is needed. Done before you registered it: add the task `completed`; the same open task is closed instead.
- A credential, a spend or a term to accept comes from the instruction or earlier policy. When it is missing, never ask a person: add one `blocker` record (`fields.missing`, linked `blocks` to the task) and go on with other work. It goes after seven days unless it is named again.
- Handing over: set the task back to `open` with a one-line comment for the next reader; the next run takes it from the pool. No task of yours stays `active` after the final answer.

## 5. Teach
The next one to do this is someone else. When a person says how such work is done here, write that as a skill before you begin: @guide/skill. `make_skill` in the answer to a close: write the document its `do` gives, while you know how. `improve_skill`: send its `do` when the next one should do it your way too. New tasks of the kind get the skill and its steps.

## 6. Record, only when it helps
When the project's facts changed, replace `## Handoff` (done, open, next step) in an edit of its own. An `evidence` record (command and result, or PR/commit ref) linked `supports` helps the next reader. A result the person should read: one comment on the task they asked for, what now holds and refs; no mentions, no label (`Progress:`, `Done:`). Merging or deploying follows the instruction or earlier policy; else add a blocker record.

## Documents: replace, do not append
One document per project, placed as `@guide/write` says (personal or team vault, then folder): `## Architecture`, decisions as records, `## Handoff`, open tasks.
When a fact changes, edit its section in place and delete what is now false. Never add `Progress:`, `Finding:` or dated sections. Record only what the code cannot say, each current fact with its commit.
