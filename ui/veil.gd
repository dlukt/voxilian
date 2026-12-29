extends ColorRect

const State := preload("res://world/state.gd")
const VISUAL := ["Blind", "Dancing", "Flash", "Winds", "Sandstorm", "Heat"]
const APPEARANCE := ["Invisible", "Detected", "Evil", "Good", "Anonymous", "Feigning death", "Disguised", "Morphed"]

# A layer over the camera, below all text and controls. Only use the
# observer's projection. Never infer another player's light or alignment.
func display(state: State, reduce: bool) -> String:
    var statuses := PackedStringArray()
    var light := clampi(state.stat(12, State.SELF, 164), 0, 255)
    var visual := state.stat(13)
    var look := state.stat(14)
    var tint := Color.TRANSPARENT
    if light < 164:
        statuses.append("Darkness")
        tint = Color(0.05, 0.06, 0.18, (164 - light) * 0.0048)
    elif light > 164:
        statuses.append("Light")
        tint = Color(1.0, 0.94, 0.69, (light - 164) * 0.0016)
    if state.stat(5):
        statuses.append("Resting")
    if state.stats.get(1, {}).has(6) and not state.stat(6):
        statuses.append("Safety off")
    if state.stat(7):
        statuses.append("Second wind")
    for bit in VISUAL.size():
        if visual & (1 << bit):
            statuses.append(VISUAL[bit])
    for bit in APPEARANCE.size():
        if look & (1 << bit):
            statuses.append(APPEARANCE[bit])
    if visual & 8:
        tint = tint.blend(Color(0.47, 0.78, 0.90, 0.08))
    if visual & 16:
        tint = tint.blend(Color(0.73, 0.46, 0.18, 0.23))
    if visual & 32:
        tint = tint.blend(Color(0.97, 0.31, 0.18, 0.14))
    if visual & 1:
        tint = Color(0.025, 0.035, 0.05, 0.97)
    if visual & 4:
        tint = Color(0.11, 0.16, 0.21, 0.95) if reduce else Color(1, 0.99, 0.91, 0.95)
    color = tint
    visible = tint.a > 0
    return "    ·    ".join(statuses)
