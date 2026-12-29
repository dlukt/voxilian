extends Node

# Short, non-musical Foley. Shape filtered noise, resonant impacts and
# air transients once. Reuse the samples and a bounded pool of sources.
const RATE := 22050
const EFFECT := ["", "swish", "thump", "crash", "focus", "miss", "burst", "miss", "focus"]
static var _samples: Dictionary[String, AudioStreamWAV] = {}
var _sources: Array[AudioStreamPlayer3D] = []
var _index := 0
var _ui := AudioStreamPlayer.new()
var _boots := AudioStreamPlayer.new()
var _previous := Vector3.INF
var _travel := 0.0
var _left := false

func _ready() -> void:
    if _samples.is_empty():
        _sample("shoe", 0.115, 0.32, 123, 0.4)
        _sample("grass", 0.16, 0.55, 76, 0.20)
        _sample("button", 0.055, 0.36, 550, 0.33)
        _sample("bag", 0.15, 0.54, 1860, 0.47)
        _sample("thump", 0.19, 0.47, 105, 0.66)
        _sample("crash", 0.42, 0.27, 86, 0.43)
        _sample("swish", 0.23, 0.24, 0, 0.16, true)
        _sample("miss", 0.22, 0.86, 0, 0.24)
        _sample("focus", 0.41, 0.22, 429, 0.24, true)
        _sample("burst", 0.32, 0.64, 183, 0.34)
    _ui.bus = &"Interface"
    _boots.bus = &"Effects"
    _boots.volume_db = -7.0
    add_child(_ui)
    add_child(_boots)
    for i in 6:
        var source := AudioStreamPlayer3D.new()
        source.bus = &"Effects"
        source.max_distance = 22
        source.unit_size = 3.0
        source.max_db = -3
        add_child(source)
        _sources.append(source)

static func _sample(key: String, duration: float, cutoff: float, hz: float, resonance: float, rise := false) -> void:
    var wav := AudioStreamWAV.new()
    wav.mix_rate = RATE
    wav.format = AudioStreamWAV.FORMAT_16_BITS
    var buffer := PackedByteArray()
    var count := roundi(RATE * duration)
    buffer.resize(count * 2)
    var rng := RandomNumberGenerator.new()
    rng.seed = key.hash()
    var noise := 0.0
    var phase := 0.0
    for i in count:
        var x := float(i) / count
        var fade := sin(PI * x) if rise else (1.0 - x)
        fade *= fade * minf(1, i / 30.0)
        noise = lerpf(noise, rng.randf_range(-1, 1), cutoff)
        phase += TAU * hz / RATE * (0.63 + (x if rise else 1.0 - x) * 0.63)
        var sample := lerpf(noise, sin(phase), resonance)
        buffer.encode_s16(i * 2, roundi(24000.0 * fade * sample))
    wav.data = buffer
    _samples[key] = wav

func stop() -> void:
    _ui.stop()
    _boots.stop()
    for source in _sources:
        source.stop()
    _previous = Vector3.INF
    _travel = 0.0

func menu(inventory := false) -> void:
    _ui.stream = _samples["bag" if inventory else "button"]
    _ui.play()

func walk(at: Vector3, terrain: RefCounted, moving: bool) -> void:
    var distance := _previous.distance_to(at)
    _previous = at
    if not moving or distance > 1.0:
        _travel = 0.0
        return
    _travel += distance
    if _travel >= 1.26:
        _travel -= 1.26
        var soft: bool = terrain.block_at(at + Vector3.DOWN) in [1, 2, 3, 11, 17, 26]
        _boots.stream = _samples["grass" if soft else "shoe"]
        _left = not _left
        _boots.pitch_scale = 1.05 if _left else 0.96
        _boots.play()

func effect(id: int, pos: Vector3) -> void:
    if id <= 0 or id >= EFFECT.size():
        return
    var sound := _sources[_index]
    _index = (_index + 1) % _sources.size()
    sound.stream = _samples[EFFECT[id]]
    sound.position = pos
    sound.play()
