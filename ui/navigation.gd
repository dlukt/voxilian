extends RefCounted

const Atlas := preload("res://world/atlas.gd")
const State := preload("res://world/state.gd")
const Catalog := preload("res://world/catalog.gd")
const MeshBuilder := preload("res://view/chunk_mesh.gd")
const Prefs := preload("res://app/preferences.gd")
const UI := preload("res://ui/widgets.gd")

var atlas := Atlas.new()
var compass := Label.new()
var waypoint := ""
var destination := Vector2.ZERO
var _heading := 0.0
var _game: Node

func _init(game: Node) -> void:
    _game = game
    compass.name = "Compass"
    compass.theme_type_variation = &"Tag"
    compass.grow_horizontal = Control.GROW_DIRECTION_BEGIN

func heading(camera: Camera3D, at: Vector2) -> void:
    var direction := -camera.global_basis.z
    _heading = atan2(direction.x, -direction.z)
    var text := "%s    ·    %s  Map" % [Atlas.direction(_heading), Prefs.key_name("map")]
    if waypoint:
        if atlas.district(at) != atlas.district(destination):
            waypoint = ""
        else:
            text += "\n" + waypoint + "    " + _bearing(at, destination)
    var book = _game.adventurer
    if book.pinned:
        text += "\n%s    %s" % [Prefs.key_name("cast"), Catalog.ability(book.pin_skill, book.pinned)]
    compass.text = text

func _bearing(at: Vector2, dest: Vector2) -> String:
    var delta := dest - at
    if delta.length() <= 1.0:
        return "Here"
    return "%s  %.0f m" % [Atlas.direction(atan2(delta.x, -delta.y)), delta.length()]

func mark(title: String, dest: Vector2) -> void:
    waypoint = title
    destination = dest
    _game.close()

func _route(list: Node, title: String, at: Vector2, dest: Vector2, key := "") -> void:
    if atlas.district(at) != atlas.district(dest):
        return
    var line := UI.row(list)
    UI.grow(UI.button(line, title, mark.bind(title, dest), key))
    var label := UI.label(line, _bearing(at, dest), &"Tag")
    label.custom_minimum_size.x = 78

func open() -> void:
    var state: State = _game.state
    var at := Atlas.point(state.entities[State.SELF].pos)
    _game.open("map", atlas.location(at), "Local map    /    North up", 728, 562)
    var menu = _game.menu
    UI.note(menu.header, atlas.rules(at))
    var row := UI.row(menu.body)
    var left := UI.column(row)
    left.size_flags_horizontal = Control.SIZE_SHRINK_BEGIN
    var chart := Chart.new()
    chart.plot(state, _heading, waypoint, destination, atlas.shrines.values())
    left.add_child(chart)
    UI.note(left, "Triangle   You     ·     Gold   Services\nRed   Creatures     ·     Blue   Travelers")
    var list := UI.column(row)
    UI.label(list, "TRACK A DESTINATION", &"Tag")
    for title: String in atlas.shrines:
        _route(list, "+  %s   ·   3× vigor" % title, at, atlas.shrines[title], "Track" + title)
    for title: String in atlas.portals:
        _route(list, title, at, atlas.portals[title], "Gate" + title.replace(" ", ""))
    var services := []
    for id in state.entities:
        var e := state.entities[id]
        if e.kind in [State.NPC, State.NODE] and not state.stat(14, id) & 1:
            var dest := Atlas.point(e.pos)
            services.append([Catalog.entity(state.appearance(id)), dest, at.distance_to(dest)])
    services.sort_custom(func(a, b): return a[2] < b[2])
    if services:
        UI.label(list, "SERVICES & NODES", &"Tag")
        for entry in services:
            _route(list, entry[0], at, entry[1])
    if atlas.district(at) == "Mainland":
        UI.label(list, "SETTLEMENTS", &"Tag")
        for title in atlas.places:
            _route(list, title, at, atlas.places[title])
    if waypoint:
        UI.button(menu.footer, "Clear marker", mark.bind("", Vector2.ZERO))
    UI.button(menu.footer, "Nearby", _game.nearby)
    UI.button(menu.footer, "Field guide", guide)

func guide() -> void:
    _game.open("guide", "Your first trip", "Field guide")
    var menu = _game.menu
    UI.button(menu.footer, "Map", open)
    var keys := Prefs.key_name
    var notes := {
        "Market": "Choose the Fletcher on the map. Turn to the compass direction and walk within 3 m. Aim and press %s to shop. The first arrow lot costs 200 coins." % keys.call("interact"),
        "Travel": "Leave by the west gate and follow the road through the purple arch to reach the Western Vaults. The return is east of the landing. The east road out of Saltwind leads to Greenbank.",
        "Hunting": "Select one Young Rat on the east road with a click or %s. Get within 2 m. Tap %s or %s for one swing, or hold either key to keep attacking that rat. Release to stop. Aim down and take drops with %s." % [keys.call("nearby"), keys.call("interact"), keys.call("attack"), keys.call("pickup")],
        "Combat skills": "Bare hands use Punch and Brawling. Equip the starter mace in %s to use Slash and Mace. Open %s to see your skills and swing count. Switching proficiency starts a new count on the next swing." % [keys.call("show_pack"), keys.call("abilities")],
        "Practice": "From swing %d, each hit can improve your attack skill or proficiency. Misses count toward practice. You stay ready until you gain or switch proficiency. Dodge can improve after a kill if you evaded an attack. Check %s for recent gains." % [_game.state.practice_threshold(), keys.call("chat")],
        "Magic": "Open %s to cast a spell or use a skill. Pin an ability to use it with %s. Some spells need a target, reagents or time standing still." % [keys.call("abilities"), keys.call("cast")],
        "Company": "Use %s for chat. Select a traveler and press %s to offer a trade. Review the new terms after each change." % [keys.call("chat"), keys.call("trade")],
        "Rest": "Retreat inside Saltwind’s gate. Press %s to rest or stand. Rest restores vigor up to the limit beside your bars. HP recovers separately. Track the Shrine on your map for 3× vigor recovery." % keys.call("rest"),
        "Survival": "Check your safety in your pack. Death can cost your gear. In the Underworld walk north through the arch to return to Saltwind."
    }
    for key in notes:
        UI.label(menu.body, key.to_upper(), &"Tag")
        UI.note(menu.body, notes[key])

class Chart extends Control:
    const EDGE := 64
    const SCALE := 5
    var _terrain: ImageTexture
    var _marks := []
    var _angle: float
    var _marker := Vector2.INF
    var _shrines: Array[Vector2] = []

    # A snapshot of the walkable layer only. Roofs must not hide a way in.
    func plot(state: State, yaw: float, title: String, dest: Vector2, shrines: Array) -> void:
        custom_minimum_size = Vector2.ONE * EDGE * SCALE
        texture_filter = CanvasItem.TEXTURE_FILTER_NEAREST
        var center := Atlas.point(state.entities[State.SELF].pos)
        var corner := center - Vector2.ONE * EDGE / 2
        for shrine: Vector2 in shrines:
            _shrines.append((shrine - corner) * SCALE)
        _angle = yaw
        if title:
            _marker = (dest - corner) * SCALE
        var image := Image.create_empty(EDGE, EDGE, false, Image.FORMAT_RGB8)
        var colors := {-1: UI.INK, 0: Color("243a4b")}
        for id in state.terrain.materials:
            if id:
                colors[id] = Color(MeshBuilder.PALETTE.get(state.terrain.materials[id], "344550"))
        for x in EDGE:
            for y in EDGE:
                var pos := Vector3(corner.x + x, 0, corner.y + y)
                var block := state.terrain.block_at(pos)
                var color: Color = colors[block if block else state.terrain.block_at(pos + Vector3.DOWN)]
                image.set_pixel(x, y, color.darkened(0.70 if block else 0.28))
        _terrain = ImageTexture.create_from_image(image)
        for id in state.entities:
            if id == State.SELF or state.stat(14, id) & 1:
                continue
            var point := (Atlas.point(state.entities[id].pos) - corner) * SCALE
            var kind: int = state.appearance(id).kind
            if kind in [State.NPC, State.HOSTILE, State.PLAYER, State.NODE]:
                _marks.append([point, kind])

    func _draw() -> void:
        var bounds := Rect2(Vector2.ZERO, custom_minimum_size)
        draw_texture_rect(_terrain, bounds, false)
        for row in _marks:
            var point: Vector2 = row[0]
            if bounds.grow(-6).has_point(point):
                var color := UI.GOLD
                if row[1] == State.HOSTILE:
                    color = UI.CORAL
                elif row[1] == State.PLAYER:
                    color = Color("7ed4ff")
                draw_circle(point, 5, UI.INK)
                draw_circle(point, 3.5, color)
        for point in _shrines:
            if bounds.grow(-8).has_point(point):
                draw_circle(point, 8, UI.INK)
                draw_line(point - Vector2(5, 0), point + Vector2(5, 0), UI.MINT, 3.0)
                draw_line(point - Vector2(0, 5), point + Vector2(0, 5), UI.MINT, 3.0)
        if bounds.has_point(_marker):
            draw_circle(_marker, 9, UI.MINT, false, 2.0)
        var center := bounds.get_center()
        draw_circle(center, 9, UI.INK)
        var triangle := PackedVector2Array()
        for v in [Vector2(0, -9), Vector2(6, 6), Vector2(-6, 6)]:
            triangle.append(center + v.rotated(_angle))
        draw_colored_polygon(triangle, Color.WHITE)
        draw_rect(bounds, UI.MUTED, false, 1)
