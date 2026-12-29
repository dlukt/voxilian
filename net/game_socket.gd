extends RefCounted

const Wire := preload("res://net/wire.gd")
const OUT_BYTES := 262144
const MAX_PENDING := 128
enum State { CLOSED, CONNECTING, OPEN, CLOSING }

var state := State.CLOSED
var fault := ""
var _peer := WebSocketPeer.new()
var _pending: Array[PackedByteArray] = []
var _bytes := 0
var _deadline := 0

static func valid_url(url: String) -> bool:
    # Plaintext is reserved for the local Compose profile.
    var pattern := RegEx.create_from_string(
        "^ws://127[.]0[.]0[.]1:[0-9]{1,5}/ws$|^wss://[a-zA-Z0-9.-]+(:[0-9]{1,5})?/ws$")
    return pattern.search(url) != null

func open(url: String, now: int) -> bool:
    if state != State.CLOSED or not valid_url(url):
        return false
    _peer = WebSocketPeer.new()
    _peer.inbound_buffer_size = 2097152
    _peer.outbound_buffer_size = OUT_BYTES
    _peer.max_queued_packets = 2048
    _peer.heartbeat_interval = 10.0
    fault = ""
    if _peer.connect_to_url(url) != OK:
        abort("Could not reach the world server.")
        return false
    state = State.CONNECTING
    _deadline = now + 15000
    return true

func poll(now: int) -> void:
    if state == State.CLOSED:
        return
    if state == State.CONNECTING and now >= _deadline:
        abort("The connection timed out.")
        return
    _peer.poll()
    match _peer.get_ready_state():
        WebSocketPeer.STATE_OPEN:
            if state == State.CONNECTING:
                _peer.set_no_delay(true)
                state = State.OPEN
            flush()
        WebSocketPeer.STATE_CLOSING:
            if state != State.CLOSING:
                close(now)
            elif now >= _deadline:
                abort(fault)
        WebSocketPeer.STATE_CLOSED:
            abort(fault if state == State.CLOSING else "Connection lost. Sign in again to reconnect.")

func available() -> int:
    return _peer.get_available_packet_count() if state == State.OPEN else 0

func take() -> PackedByteArray:
    var packet := _peer.get_packet()
    if (_peer.get_packet_error() != OK or _peer.was_string_packet()
            or packet.size() < Wire.HEADER or packet.size() > Wire.FRAME_LIMIT):
        abort("Unexpected packet from the world server.")
        return PackedByteArray()
    return packet

func send(packet: PackedByteArray) -> bool:
    if state != State.OPEN or packet.size() < Wire.HEADER or packet.size() > Wire.FRAME_LIMIT:
        return false
    if _bytes + packet.size() > OUT_BYTES or _pending.size() >= MAX_PENDING:
        abort("The connection is too slow. Reconnect for a fresh world.")
        return false
    _pending.append(packet.duplicate())
    _bytes += packet.size()
    return true

func flush() -> void:
    while state == State.OPEN and not _pending.is_empty():
        var packet := _pending[0]
        if _peer.get_current_outbound_buffered_amount() + packet.size() + 16 > OUT_BYTES:
            return
        if _peer.send(packet, WebSocketPeer.WRITE_MODE_BINARY) != OK:
            abort("Could not send game data.")
            return
        _pending.pop_front()
        _bytes -= packet.size()

func close(now: int) -> void:
    if state == State.CONNECTING:
        abort("")
    elif state == State.OPEN:
        state = State.CLOSING
        _deadline = now + 2500
        _peer.close()

func abort(reason: String) -> void:
    _pending.clear()
    _bytes = 0
    if _peer.get_ready_state() != WebSocketPeer.STATE_CLOSED:
        _peer.close(-1)
    fault = reason
    state = State.CLOSED
