GUIDANCE = "__THEGRAM_GUIDANCE__"


def register(ctx):
    def turn(is_first_turn=False, parent_session_id="", **_):
        return {"context": GUIDANCE} if is_first_turn and not parent_session_id else None

    ctx.register_hook("pre_llm_call", turn)
