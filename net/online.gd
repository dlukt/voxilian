extends RefCounted

# One writer for the entire account session. Poll it even when a menu is open.
signal received(frame: Dictionary)
signal notice(message: String)
signal failed(message: String)

const Socket := preload("res://net/game_socket.gd")
const Session := preload("res://net/session.gd")
const Phase := Session.Phase
const Codec := preload("res://net/codec.gd")
const TIMEOUT := 15000
const ERRORS := {
    1: "That action is unavailable right now.",
    2: "The server could not read this request. Check the client version.",
    3: "Your session expired. Sign in again.",
    4: "Your account entered the world elsewhere.",
    5: "That character is already in use.",
    6: "The server is busy. Please try again.",
    7: "That name is taken. Try another.",
    8: "That slot is occupied. Refresh the list.",
    9: "Check the six attributes and your points.",
    10: "Check the starting abilities and your points.",
    11: "Slow down a moment, then try again.",
    12: "That target is no longer available.",
    13: "Action denied. Check your range and requirements."
}

var socket := Socket.new()
var session := Session.new()
var terrain_bytes := 0
var _hello := ""
var _now := 0
var _sample := 0
var _deadline := 0
var _renewal_deadline := 0
var _unacked := 0
var _last_ack := 0
var _active := false

func start(url: String, access: String, now: int) -> void:
    socket.abort("")
    session.close()
    session = Session.new()
    session.server_seq = 0
    session.client_seq = 0
    _now = now
    _deadline = now + TIMEOUT
    _renewal_deadline = 0
    _sample = now
    _unacked = 0
    terrain_bytes = 0
    _hello = access
    _active = true
    if access.is_empty() or not socket.open(url, now):
        _fail("Cannot open the game connection. Check the server address.")

func tick(now: int) -> int:
    return (session.server_tick + maxi(0, now - _sample) / 50) & 0xffffffff

func playing() -> bool:
    return session.phase == Phase.PLAYING and not session.leaving

func poll(now: int) -> void:
    _now = now
    socket.poll(now)
    if not _active:
        return
    if socket.state == Socket.State.CLOSED:
        _fail(socket.fault if socket.fault else "The server closed the connection.")
        return
    if (_deadline and now >= _deadline) or (_renewal_deadline and now >= _renewal_deadline):
        _fail("The server did not respond. Reconnect for a fresh session.")
        return
    if socket.state != Socket.State.OPEN:
        return
    if not _hello.is_empty():
        send(100, {"client_version": 1, "proto_version": 1, "access_token": _hello})
        _hello = ""
    # Bound one pass independently of frame rendering and the mesh queue.
    for i in mini(384, socket.available()):
        var packet := socket.take()
        if packet.is_empty():
            _fail(socket.fault if socket.fault else "Unexpected game data.")
            return
        var frame := Codec.decode(packet)
        if not session.accept(frame):
            _fail("Unsupported world. Check the client version." if frame.get("opcode") == 200
                else "Incomplete world data. Reconnect for a fresh session.")
            return
        _sample = now
        if frame.opcode == 218:
            terrain_bytes += packet.size()
        if playing():
            _unacked += 1
        _handle(frame)
        if not _active:
            return
        if _unacked >= 64 or frame.opcode in [219, 212]:
            acknowledge()
        if not _active:
            return
        received.emit(frame)
        # Presentation callbacks may disconnect or cancel a staged entry.
        if not _active:
            return
        if socket.state != Socket.State.OPEN:
            _fail(socket.fault if socket.fault else "Connection interrupted. Please reconnect.")
            return
        if playing() and frame.opcode == 215:
            send(120)
        if not _active:
            return
    if _unacked and now - _last_ack >= 50:
        acknowledge()
    socket.flush()

func _handle(frame: Dictionary) -> void:
    var p: Dictionary = frame.payload
    match frame.opcode:
        200: send(121)
        201: _renewal_deadline = 0
        202:
            var message: String = ERRORS.get(p.code, "The server declined this request (%d)." % p.code)
            # Only in-world denials carry player guidance, such as a tutor's
            # point requirement. Routing and recovery depend on the code.
            if (p.code == 13 and playing() and not p.message.is_empty()
                    and p.message.length() <= 192 and p.message.strip_escapes() == p.message):
                message = p.message
            if p.code in [3, 4] or session.phase == Phase.CONNECTED:
                _fail(message)
            else:
                if session.phase == Phase.AUTHENTICATED:
                    _deadline = 0
                notice.emit(message)
        216, 219:
            _deadline = 0
        217:
            if not p.ok:
                _deadline = 0
                notice.emit("That character request was rejected. Check your choices or refresh.")
            elif p.op != Session.ENTER_WORLD:
                send(121)
        203, 218:
            if session.phase == Phase.STAGING:
                _deadline = _now + TIMEOUT

func send(opcode: int, payload: Dictionary = {}) -> bool:
    if not _active or socket.state != Socket.State.OPEN or opcode < 100 or opcode > 126:
        return false
    if session.world != null and session.world.dead and opcode >= 102 and opcode <= 120:
        return false
    if ((opcode in [122, 123, 124] and (session.phase != Phase.AUTHENTICATED or session.pending_op))
            or ((opcode in [125, 126] or (opcode >= 102 and opcode <= 120)) and not playing())):
        return false
    if opcode in [111, 112]:
        if session.world.trade.is_empty():
            return false
        acknowledge()
    var seq := (session.client_seq + 1) & 0xffffffff
    var stamp := tick(_now)
    var packet := Codec.encode(opcode, payload, seq, stamp)
    if packet.is_empty():
        notice.emit("Check the length and values of your request.")
        return false
    if not socket.send(packet) or not session.accept({"opcode": opcode, "payload": payload,
            "seq": seq, "tick": stamp, "version": 1}, false):
        _fail("Could not send game data. Please reconnect.")
        return false
    if opcode in [100, 121, 122, 123, 124, 126]:
        _deadline = _now + TIMEOUT
    elif opcode == 101:
        _renewal_deadline = _now + TIMEOUT
    socket.flush()
    return true

func acknowledge() -> void:
    if _unacked and playing() and send(125, {"ack_seq": session.server_seq}):
        _last_ack = _now
        _unacked = 0

func leave() -> bool:
    acknowledge()
    return send(126) and send(121)

func stop() -> void:
    _active = false
    _hello = ""
    session.close()
    socket.close(_now)

func _fail(message: String) -> void:
    _active = false
    _hello = ""
    session.close()
    socket.abort("")
    failed.emit(message)
