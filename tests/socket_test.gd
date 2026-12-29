extends RefCounted

const Socket := preload("res://net/game_socket.gd")

func test_binary_websocket_order_and_close() -> bool:
    var listener := TCPServer.new()
    if listener.listen(0, "127.0.0.1") != OK:
        return false
    var game := Socket.new()
    var remote := WebSocketPeer.new()
    remote.inbound_buffer_size = 131072
    remote.max_queued_packets = 512
    if not game.open("ws://127.0.0.1:%d/ws" % listener.get_local_port(), 0):
        return false
    for i in 200:
        game.poll(i)
        if listener.is_connection_available():
            if remote.accept_stream(listener.take_connection()) != OK:
                return false
        remote.poll()
        if game.state == Socket.State.OPEN and remote.get_ready_state() == WebSocketPeer.STATE_OPEN:
            break
        OS.delay_msec(1)
    listener.stop()
    if game.state != Socket.State.OPEN:
        return false
    var frame := PackedByteArray()
    frame.resize(65536)
    frame[0] = 100
    if not game.send(frame):
        return false
    frame.append(1)
    if game.send(frame):
        return false
    frame.resize(12)
    var read := 0
    var written := 0
    for i in 120:
        frame.encode_u32(4, i)
        if remote.send(frame, WebSocketPeer.WRITE_MODE_BINARY) != OK:
            return false
    # Delayed polling must drain the whole burst in order.
    for i in 400:
        remote.poll()
        if i >= 5:
            game.poll(i + 200)
        if remote.get_available_packet_count() > 0:
            var hello := remote.get_packet()
            if hello.size() != 65536 or remote.was_string_packet() or hello[0] != 100:
                return false
            written += 1
        while game.available() > 0:
            var packet := game.take()
            if packet.size() != 12 or packet.decode_u32(4) != read:
                return false
            read += 1
        if read == 120 and written == 1:
            break
        OS.delay_msec(1)
    remote.close()
    for i in 200:
        remote.poll()
        game.poll(700 + i)
        if game.state == Socket.State.CLOSED:
            break
        OS.delay_msec(1)
    return read == 120 and written == 1 and game.state == Socket.State.CLOSED and not game.send(frame)

func test_reject_insecure_targets_and_stalled_handshake() -> bool:
    var game := Socket.new()
    for endpoint in ["ws://example.org/ws", "ws://127.0.0.1.example.org/ws", "ws://127.0.0.1:42@host/ws", "http://127.0.0.1/ws"]:
        if game.open(endpoint, 0):
            return false
    var listener := TCPServer.new()
    if listener.listen(0, "127.0.0.1") != OK:
        return false
    if not game.open("ws://127.0.0.1:%d/ws" % listener.get_local_port(), 0):
        return false
    game.poll(15001)
    listener.stop()
    return game.state == Socket.State.CLOSED and not game.fault.is_empty()
