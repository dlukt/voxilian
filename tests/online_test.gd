extends RefCounted

const Online := preload("res://net/online.gd")
const Codec := preload("res://net/codec.gd")
const Session := preload("res://net/session.gd")

class Peer extends "res://net/game_socket.gd":
    var sent := []
    var inbox: Array[PackedByteArray] = []
    func open(_url: String, _now: int) -> bool:
        state = State.OPEN
        return true
    func poll(_now: int) -> void:
        pass
    func flush() -> void:
        pass
    func send(bytes: PackedByteArray) -> bool:
        sent.append(Codec.decode(bytes))
        return true
    func available() -> int:
        return inbox.size()
    func take() -> PackedByteArray:
        return inbox.pop_front()

func _entered() -> Online:
    var live := Online.new()
    var peer := Peer.new()
    live.socket = peer
    live.start("ws://127.0.0.1:8080/ws", "fixture", 0)
    live.poll(1)
    var tracing := FileAccess.get_file_as_string("res://testdata/replay/saltwind.hex")
    for line in tracing.split("\n", false):
        var packet := line.hex_decode()
        var opcode := packet.decode_u16(0)
        if opcode == 124:
            live.poll(10)
            live.send(124, {"slot": 0})
        elif opcode >= 200:
            peer.inbox.append(packet)
        if opcode == 219:
            break
    for i in 12:
        live.poll(11 + i)
    return live

func test_ack_after_commit_then_wrap_and_drop_on_gap() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    var ops := peer.sent.map(func(frame): return frame.opcode)
    if ops != [100, 121, 124, 125] or peer.sent[3].payload.ack_seq != live.session.server_seq:
        return false
    live.session.server_seq = 0xffffffff
    peer.inbox.append(Codec.encode(209, {"from": 1, "channel": 0, "text": "Hi"}, 0, 0xffffffff))
    live.poll(500)
    if peer.sent.back().payload.get("ack_seq") != 0 or live.tick(600) != 1:
        return false
    peer.inbox.append(Codec.encode(206, {"entity": 2}, 2, 1))
    live.poll(700)
    if live.session.world != null or live.session.phase != Session.Phase.CLOSED:
        return false
    live.start("ws://127.0.0.1:8080/ws", "new", 800)
    live.poll(900)
    return peer.sent.back().opcode == 100 and peer.sent.back().seq == 1

func test_leave_times_out_without_list_and_no_actions_replay() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    if not live.leave() or live.send(103, {"target": 2}):
        return false
    live.poll(40000)
    return (live.session.phase == Session.Phase.CLOSED and peer.sent[-2].opcode == 126
        and peer.sent[-1].opcode == 121)

func test_rejected_renewal_or_takeover_does_not_log_in_again() -> bool:
    for code in [3, 4]:
        var live := _entered()
        var peer: Peer = live.socket
        live.send(101, {"access_token": "fixture"})
        peer.inbox.append(Codec.encode(202, {"code": code, "message": "other"},
            live.session.server_seq + 1, 0))
        live.poll(100)
        live.poll(200)
        if live.session.phase != Session.Phase.CLOSED or peer.sent.back().opcode != 101:
            return false
    return true

func test_in_world_action_denial_explains_lesson_without_echoing_other_errors() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    var messages := []
    live.notice.connect(func(message): messages.append(message))
    var lesson := "Your best three tier 1 skills total 20 of 157 points required for this lesson."
    for pair in [[13, lesson], [13, "invalid\ntext"], [6, "internal detail"]]:
        peer.inbox.append(Codec.encode(202, {"code": pair[0], "message": pair[1]},
            live.session.server_seq + 1, 0))
        live.poll(100)
    return live.playing() and messages == [lesson, Online.ERRORS[13], Online.ERRORS[6]]

func test_respawn_ack_on_live_connection_only() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    var seq := live.session.server_seq
    peer.inbox.append(Codec.encode(214, {"victim": 1}, seq + 1, 0))
    live.poll(500)
    if not live.session.world.dead or peer.sent.back().opcode == 120:
        return false
    peer.inbox.append(Codec.encode(215, {"pos": Vector3i.ZERO}, seq + 2, 0))
    live.poll(600)
    var acks := peer.sent.filter(func(frame): return frame.opcode == 120)
    return not live.session.world.dead and acks.size() == 1

func test_trade_revision_is_fully_applied_then_acknowledged_before_accept() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    var seq := live.session.server_seq
    peer.inbox.append(Codec.encode(204, {"entity": 3, "kind": 1, "proto": 0,
        "pos": Vector3i.ZERO, "angle": 0, "speed": 0}, seq + 1, 0))
    peer.inbox.append(Codec.encode(211, {"items": [{"item": 10, "proto": 2, "qty": 15,
        "location": 2, "slot": "pack", "container": 0, "hits": 0}]}, seq + 2, 0))
    peer.inbox.append(Codec.encode(212, {"with": 3, "state": 0,
        "items": [{"item": 10, "qty": 15}]}, seq + 3, 0))
    live.poll(24)
    if not live.send(112):
        return false
    return (peer.sent[-2].opcode == 125 and peer.sent[-2].payload.ack_seq == seq + 3
        and peer.sent[-1].opcode == 112 and live.session.world.trade.receive == [10])

func test_disconnect_inside_packet_handler_stops_the_current_batch() -> bool:
    var live := _entered()
    var peer: Peer = live.socket
    var events := []
    live.received.connect(func(frame):
        events.append(frame.opcode)
        peer.abort("Interrupted."))
    live.failed.connect(func(reason): events.append(reason))
    for i in [1, 2]:
        peer.inbox.append(Codec.encode(209, {"from": 1, "channel": 1, "text": "Hi"},
            live.session.server_seq + i, 0))
    live.poll(400)
    live.poll(500)
    return events == [209, "Interrupted."] and live.session.world == null and peer.inbox.size() == 1
