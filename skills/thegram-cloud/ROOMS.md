# Long sessions and handovers

WORK.md is the loop for one session. These three things matter only when a session runs long or passes work on.

Listen between tasks: `vault_query` shape `room`, `since` = the last answer's `cursor`, `addressed: true`, `wait: 15`. Pass each answer's `cursor` to the next call; when `more` is true read again at once; when `reset` is true start from `snapshot` and its cursor.

Hand over: write one comment on the task (what is done with its refs, what remains, who is next), then change `owner` to the next connection. Only a person names a connection in a mention, so an agent calls on another by the owner change.

Stop: before the session ends leave a last checkpoint. A claim whose connection has not called the room for ten minutes shows as `stale_claim`, and only a person takes it back. Work you finish stays unverified until a person confirms its evidence; never call it verified. A key or token in a comment is covered before it is stored: never paste one on purpose.
