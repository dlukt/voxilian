extends Node3D

const Burst := preload("res://view/burst.gd")
const Sound := preload("res://view/sound.gd")
const Terrain := preload("res://world/terrain.gd")
const State := preload("res://world/state.gd")
const ChunkMesh := preload("res://view/chunk_mesh.gd")
const Landmarks := preload("res://view/landmarks.gd")
const Actor := preload("res://view/actor.gd")
const HeldItem := preload("res://view/held_item.gd")

@export var surface: Material
@onready var ground: Node3D = $Ground
@onready var actors: Node3D = $Actors

var hand := HeldItem.new()
var reduced_motion := false:
    set(value):
        reduced_motion = value
        hand.reduced_motion = value
var _terrain: Terrain
var _queue: Array[Vector2i] = []
var _built: Dictionary[Vector2i, MeshInstance3D] = {}
var _known: Dictionary[Vector2i, PackedByteArray] = {}
var _revision := -1
var _actors: Dictionary[int, Actor] = {}

var sound := Sound.new()
var effects := Node3D.new()
var _decor := Landmarks.new()

func _ready() -> void:
    hand.name = "HeldItem"
    $Player/Eyes.add_child(hand)
    $Player.capture_changed.connect(hand.capture)
    add_child(sound)
    effects.name = "Effects"
    add_child(effects)
    add_child(_decor)
    _decor.survey(null)

func clear() -> void:
    hand.reset()
    _decor.survey(null)
    sound.stop()
    _terrain = null
    _revision = -1
    _known.clear()
    _built.clear()
    _actors.clear()
    _queue.clear()
    for group in [ground, actors, effects]:
        for child in group.get_children():
            group.remove_child(child)
            child.queue_free()

func effect(p: Dictionary) -> void:
    var at := Vector3(p.pos) / 1000.0 + Vector3.UP
    if p.id < 1 or p.id >= Burst.TINT.size() or at.distance_squared_to($Player.position) > 484.0:
        return
    sound.effect(p.id, at)
    if reduced_motion or effects.get_child_count() >= 16 or p.target == State.SELF:
        return
    var flare := Burst.new()
    effects.add_child(flare)
    flare.place(p.id, at)

func display(terrain: Terrain, at: Vector3) -> void:
    if _terrain != null:
        clear()
    _terrain = terrain
    _cover(at)

func land(at: Vector3) -> void:
    _terrain.preview_landing(at)
    _cover(at)

func _cover(at: Vector3) -> void:
    _schedule(at)
    # Cover the four chunks meeting at spawn immediately.
    for i in mini(_queue.size(), 4):
        _build_next()

func _schedule(at: Vector3) -> void:
    if _terrain == null or _revision == _terrain.revision:
        return
    _revision = _terrain.revision
    _decor.survey(_terrain)
    var surfaces := _terrain.surfaces()
    var needed := {}
    for key in _queue:
        if surfaces.has(key):
            needed[key] = true
    var changed := []
    for key in _known.keys():
        if not surfaces.has(key):
            if _built.has(key):
                ground.remove_child(_built[key])
                _built[key].queue_free()
                _built.erase(key)
            changed.append(key)
            _known.erase(key)
    for key in surfaces:
        if not _known.has(key) or _known[key] != surfaces[key]:
            _known[key] = surfaces[key]
            needed[key] = true
            changed.append(key)
    # A neighbor gaining or losing a shared face invalidates that edge.
    for key: Vector2i in changed:
        for step: Vector2i in [Vector2i.LEFT, Vector2i.RIGHT, Vector2i.UP, Vector2i.DOWN]:
            if _built.has(key + step):
                needed[key + step] = true
    _queue.assign(needed.keys())
    var center := Vector2(at.x, at.z) / Terrain.EDGE - Vector2(0.5, 0.5)
    _queue.sort_custom(func(a: Vector2i, b: Vector2i) -> bool:
        return center.distance_squared_to(a) > center.distance_squared_to(b))

func _process(_delta: float) -> void:
    _schedule($Player.position)
    if _terrain:
        sound.walk($Player.position, _terrain, $Player.captured and $Player.held() != 0)
    var until := Time.get_ticks_usec() + 4000
    while not _queue.is_empty() and Time.get_ticks_usec() < until:
        _build_next()

func _build_next() -> void:
    var key: Vector2i = _queue.pop_back()
    if _built.has(key):
        _built[key].mesh = ChunkMesh.build(_terrain, key)
        return
    var instance := MeshInstance3D.new()
    _built[key] = instance
    instance.mesh = ChunkMesh.build(_terrain, key)
    instance.material_override = surface
    instance.position = ChunkMesh.origin(key)
    ground.add_child(instance)

func sync(state: State) -> void:
    hand.sync(state)
    _schedule($Player.position)
    for handle in _actors.keys():
        if not state.entities.has(handle):
            actors.remove_child(_actors[handle])
            _actors[handle].queue_free()
            _actors.erase(handle)
    for handle in state.entities:
        if handle == State.SELF:
            continue
        var entry := state.entities[handle]
        if not _actors.has(handle):
            var actor := Actor.new()
            actor.name = "Actor%d" % handle
            actors.add_child(actor)
            actor.setup(entry)
            _actors[handle] = actor
        var actor := _actors[handle]
        actor.reduced_motion = reduced_motion
        actor.sync(entry, state.appearance(handle), state.target == handle, $Player.position)
