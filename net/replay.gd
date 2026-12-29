extends RefCounted

const Session := preload("res://net/session.gd")
const Wire := preload("res://net/wire.gd")
const PATH := "res://testdata/replay/saltwind.hex"

enum Status { STOPPED, RUNNING, COMPLETE, FAILED }

var session := Session.new()
var status := Status.STOPPED
var _frames: Array[PackedByteArray] = []
var _cursor := 0
var _tick := 0

func start() -> void:
    stop()
    if _frames.is_empty():
        for line in FileAccess.get_file_as_string(PATH).split("\n", false):
            var bytes := line.strip_edges().hex_decode()
            if bytes.size() < Wire.HEADER or bytes.size() > Wire.FRAME_LIMIT:
                _frames.clear()
                break
            _frames.append(bytes)
    if _frames.is_empty():
        status = Status.FAILED
        return
    session = Session.new()
    status = Status.RUNNING
    _cursor = 0
    _tick = _frames[0].decode_u32(8)
    advance()

# One call per simulated tick. The wall clock and render rate never
# determine which packets are visible together.
func advance() -> void:
    if status != Status.RUNNING:
        return
    while _cursor < _frames.size():
        var bytes := _frames[_cursor]
        var stamp := bytes.decode_u32(8)
        if Wire.after(stamp, _tick):
            break
        if stamp != _tick or not session.apply(bytes, bytes.decode_u16(0) >= 200):
            stop()
            status = Status.FAILED
            return
        _cursor += 1
    _tick = (_tick + 1) & 0xffffffff
    if _cursor == _frames.size():
        if session.world == null:
            stop()
            status = Status.FAILED
        else:
            status = Status.COMPLETE

func stop() -> void:
    session.close()
    status = Status.STOPPED
