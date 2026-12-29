extends RefCounted

const Codec := preload("res://net/codec.gd")
const State := preload("res://world/state.gd")
const Terrain := preload("res://world/terrain.gd")
const Move := preload("res://world/movement.gd")

enum Phase { CONNECTED, AUTHENTICATED, ENTERING, STAGING, PLAYING, CLOSED }
const ENTER_WORLD := 3
const RETRY := 6

var phase := Phase.CONNECTED
var welcome := {}
var characters := []
var client_seq := -1
var server_seq := -1
var server_tick := 0
var world: State
var leaving := false
var pending_op := 0
var _pending: State
var _cells: Array[Vector2i] = []
var _sealed := false
var _owner_cell: Vector2i

# The replay begins immediately after hello. The two directions have
# independent sequence spaces, just as on a socket.
func apply(bytes: PackedByteArray, inbound: bool = true) -> bool:
    return accept(Codec.decode(bytes), inbound)

func accept(frame: Dictionary, inbound: bool = true) -> bool:
    var last := server_seq if inbound else client_seq
    if (frame.is_empty() or frame.version == 0 or (frame.opcode >= 200) != inbound
            or (last >= 0 and frame.seq != ((last + 1) & 0xffffffff))
            or not _dispatch(frame.opcode, frame.payload)):
        close()
        return false
    if inbound:
        server_seq = frame.seq
        server_tick = frame.tick
    else:
        client_seq = frame.seq
    return true

func _dispatch(opcode: int, p: Dictionary) -> bool:
    if phase == Phase.CLOSED:
        return false
    if opcode == 202:
        if phase in [Phase.ENTERING, Phase.STAGING]:
            _discard()
            phase = Phase.AUTHENTICATED
        if p.code == RETRY:
            leaving = false
        pending_op = 0
        return true
    if phase == Phase.CONNECTED:
        if opcode == 100:
            return true
        if (opcode != 200 or p.chunk != Terrain.EDGE or p.aoi_radius != Terrain.RADIUS
                or p.tick_rates != [Move.TICKS] or p.mode > 1 or (p.mode == 0 and p.seed != 0)
                or p.world_version != 1 or p.server_time_ms == 0):
            return false
        welcome = p
        phase = Phase.AUTHENTICATED
        return true
    if opcode in [101, 201, 121]:
        return true
    if opcode == 216:
        var seen := {}
        for row in p.characters:
            if row.slot > 1 or seen.has(row.slot):
                return false
            seen[row.slot] = true
        characters = p.characters
        if leaving:
            leaving = false
            world = null
            phase = Phase.AUTHENTICATED
        return true
    if opcode == 217:
        if pending_op == 0 or p.op != pending_op or p.ok > 1:
            return false
        pending_op = 0
        if p.op != ENTER_WORLD or p.ok == 0:
            phase = Phase.AUTHENTICATED
            return true
        _pending = State.new()
        phase = Phase.STAGING
        return _pending.terrain.valid and (welcome.mode == 0 or _pending.terrain.procedural(welcome.seed))
    match phase:
        Phase.AUTHENTICATED:
            if opcode in [122, 123, 124] and p.slot <= 1 and pending_op == 0:
                pending_op = opcode - 121
                if opcode == 124:
                    phase = Phase.ENTERING
                return true
        Phase.STAGING:
            return _stage(opcode, p)
        Phase.PLAYING:
            if opcode == 126 and not leaving:
                leaving = true
                return true
            if opcode < 200:
                return not leaving and (opcode == 125 or (opcode >= 102 and opcode <= 120))
            return world.apply(opcode, p)
    return false

func _stage(opcode: int, p: Dictionary) -> bool:
    if opcode != 203 and not _sealed:
        var owner: Dictionary = _pending.entities.get(State.SELF, {})
        if owner.is_empty() or owner.kind != State.PLAYER:
            return false
        if _cells != Terrain.coverage(_owner_cell):
            return false
        _sealed = true
    var count := loaded_chunks()
    match opcode:
        203:
            if _sealed or _cells.size() >= Terrain.MAX_CELLS:
                return false
            if not _cells.is_empty() and _cells.back() >= p.cell:
                return false
            _cells.append(p.cell)
            for entry in p.entities:
                if entry.entity == State.SELF:
                    _owner_cell = p.cell
                if not Terrain.contains_mm(p.cell, entry.pos) or not _pending.create(entry):
                    return false
            return true
        220:
            return count == 0 and _pending.shop(p)
        218:
            return (welcome.mode == 0 and count < _cells.size() * 4 and p.cell == _cells[count / 4]
                and p.chunk == count % 4 and p.fragment == 0 and p.count == 1
                and _pending.terrain.put_chunk(p.cell, p.chunk, p.bytes))
        219:
            if welcome.mode == 0 and count != _cells.size() * 4:
                return false
            world = _pending
            world.terrain.track_cell(_owner_cell)
            _discard()
            phase = Phase.PLAYING
            return true
    return false

func expected_chunks() -> int:
    return _cells.size() * 4

func loaded_chunks() -> int:
    return _pending.terrain.chunks.size() if _pending != null else 0

func _discard() -> void:
    _pending = null
    _cells.clear()
    _sealed = false

func close() -> void:
    _discard()
    world = null
    welcome = {}
    characters = []
    server_seq = -1
    client_seq = -1
    server_tick = 0
    leaving = false
    pending_op = 0
    phase = Phase.CLOSED
