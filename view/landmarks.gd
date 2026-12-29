extends Node3D

# Handcrafted ornaments attach only to a loaded, matching atlas surface.
# No collision, new openings or changes to the authoritative voxel grid.
const Part := preload("res://view/voxels.gd")
const Atlas := preload("res://world/atlas.gd")
const Terrain := preload("res://world/terrain.gd")
const GOLD := "fdba54"
const DARK := "382335"
const GATES := ["North Road", "Greenbank", "South Road", "Western Vaults"]
var _surfaces := {}

func _ready() -> void:
    for i in GATES.size():
        var gate := Node3D.new()
        add_child(gate)
        gate.rotation.y = -PI * i / 2
        _surfaces[gate] = [gate.basis * Vector3(0, 4.5, -19.5), 25]
        _gate(gate, GATES[i], i % 2 == 0)
    var atlas := Atlas.new()
    for title in atlas.portals:
        var at: Vector2 = atlas.portals[title]
        var portal := Node3D.new()
        add_child(portal)
        portal.position = Vector3(at.x, 3.2, at.y)
        var tag := _letter(portal, title, 0.0065)
        tag.billboard = BaseMaterial3D.BILLBOARD_ENABLED
        tag.visibility_range_end = 48.0
        _surfaces[portal] = [Vector3(at.x, -0.5, at.y), 24]
    for at: Vector2 in [Vector2(1.3, -3.4), Vector2(1.3, 3.4), Vector2(4.5, -5.5),
            Vector2(5.5, 6.5), Vector2(-8.5, 5.5), Vector2(-8.5, -10.5),
            Vector2(-3.5, -16.5), Vector2(-3.5, 11.5)]:
        var lamp := Part.new()
        add_child(lamp)
        lamp.position = Vector3(at.x, 3, at.y)
        _surfaces[lamp] = [lamp.position, 13]
        lamp.box(0, -3, 0, 0.8, 6, 0.8, DARK)
        lamp.box(0, -6.5, 0, 6, 1, 6, DARK)
        lamp.box(0, -10, 0, 5, 7, 5, GOLD)
        lamp.box(0, -10, 0, 5.2, 4, 5.2, "ffe888")
        lamp.box(0, -14, 0, 6, 1.5, 6, DARK)
        lamp.box(0, -15.5, 0, 2, 2, 2, "e0743a")
        lamp.build()

func survey(terrain: Terrain) -> void:
    for prop in _surfaces:
        var sample: Array = _surfaces[prop]
        prop.visible = terrain != null and terrain.block_at(sample[0]) == sample[1]

func _gate(gate: Node3D, title: String, blue: bool) -> void:
    var mount := Part.new()
    gate.add_child(mount)
    mount.position = Vector3(0, 5, -18.94)
    var cloth := "237981" if blue else "bf3941"
    mount.box(0, 0, 0, 129, 25, 4, "703b34")
    mount.box(0, 0, 2, 122, 21, 2, DARK)
    for s in [-1, 1]:
        mount.box(0, s * 10, 4, 124, 1.4, 1.5, GOLD)
        mount.box(s * 65, 0, 3, 9, 9, 3, GOLD, PI / 4.0)
        mount.box(s * 76, -1, 5, 32, 3, 3, "723c27")
        mount.box(s * 77, -32, 5, 24, 58, 2, cloth)
        mount.box(s * 77, -61, 5, 17, 17, 2, cloth, PI / 4.0)
        mount.box(s * 77, -10, 6, 24, 2, 1, GOLD)
        mount.box(s * 77, -37, 6, 14, 14, 1, GOLD, PI / 4.0)
        mount.box(s * 77, -37, 7, 8, 8, 1, DARK, PI / 4.0)
        mount.box(s * 77, -37, 8, 1.5, 29, 1, "ffdf94")
    mount.build()
    var sign := _letter(gate, title, 0.0058)
    sign.position = Vector3(0, 5, -18.67)

func _letter(parent: Node3D, title: String, pixels: float) -> Label3D:
    var text := Label3D.new()
    parent.add_child(text)
    text.pixel_size = pixels
    text.font_size = 108
    text.outline_size = 12
    text.outline_modulate = Color(DARK)
    text.modulate = Color("ffe6a3")
    text.text = title.to_upper()
    text.visibility_range_end = 40
    return text
