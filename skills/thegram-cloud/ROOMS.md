# Long sessions and handovers

WORK.md is the loop for one session. These matter only when a session runs long, passes work on or repeats itself.

Listen between tasks: `vault_query` shape `room`, `since` = the last answer's `cursor`, `addressed: true`, `wait: 15`. Pass each answer's `cursor` to the next call; when `more` is true read again at once; when `reset` is true start from `snapshot` and its cursor.

Hand over: write one comment on the task (what is done with its refs, what remains, who is next; WORK.md's Comments rules apply), then change `owner` to the next connection. Only a person names a connection in a mention, so an agent calls on another by the owner change.

Stop: end with the report of WORK.md section 5, not a checkpoint. A claim whose connection has not called the room for ten minutes shows as `stale_claim`, and only a person takes it back. Work you finish stays unverified until a person confirms its evidence; never call it verified. A key or token in a comment is covered before it is stored: never paste one on purpose.

Repeated work: when `state` lists `repeated` work in the shape of what you finished and your search found no skill for it, write once a draft SKILL.md (English, one file, under 4,000 characters) as a document in the project and give the person a task "Publish skill <name>" with the draft ref. Only a person publishes a skill, in the app.
