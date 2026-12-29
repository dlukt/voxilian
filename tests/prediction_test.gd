extends RefCounted

const Predict := preload("res://world/prediction.gd")
const Move := preload("res://world/movement.gd")
const Terrain := preload("res://world/terrain.gd")

func _flight() -> Predict:
    var map := Terrain.new()
    var air := PackedByteArray()
    air.resize(Terrain.VOLUME)
    for z in range(-5, 5):
        map.chunks[Vector2i(0, z)] = air
    return Predict.new(map, Vector3.ZERO, 0)

func test_sample_limit_release_and_stationary_turn() -> bool:
    var p := _flight()
    var samples := []
    for i in 20:
        var payload := p.step(Move.FORWARD, 0, true, i * 50)
        if payload:
            samples.append(payload)
    if samples.size() != 10 or absf(p.feet.z + 7) > 0.0001:
        return false
    var stop := p.step(0, 0, false, 1000)
    if stop.held_dirs != 0 or stop.input_seq != 11 or p.step(0, 0, false, 1200):
        return false
    var turn := p.step(0, 1024, false, 1250)
    return turn.yaw == 1024 and turn.held_dirs == 0 and not turn.has("pos")

func test_reconcile_coalesced_and_wrapped_inputs() -> bool:
    var p := _flight()
    p.seq = 0xfffffffd
    for i in 6:
        p.step(Move.FORWARD, 0, true, i * 50)
    # Anchor ffffffff was processed without the previous input. Reapply both ticks of 0.
    p.correct(0xffffffff, Vector3(0, 0, -0.35))
    if not is_equal_approx(p.feet.z, -1.05) or p.corrections != 1:
        return false
    p.correct(0, Vector3(0, 0, -0.75))
    if p.corrections != 1:
        return false
    p.correct(0, Vector3(0, 0, -0.45))
    return p.corrections == 2 and is_equal_approx(p.feet.z, -0.45)

func test_missing_history_bounded_and_portal_keeps_sequence() -> bool:
    var p := _flight()
    for i in 240:
        p.step(Move.FORWARD, 0, false, i * 50)
    if p.history.size() > 80:
        return false
    p.correct(1, Vector3(0, 0, -40))
    if p.feet.z != -40:
        return false
    var serial := p.seq
    var teleported := p.correct(serial, Vector3(-224, 0, 0))
    return teleported and p.feet.x == -224 and p.seq == serial and p.history.is_empty()

func test_low_vigor_predicts_walk_even_when_requesting_run() -> bool:
    var p := _flight()
    p.can_run = false
    var request := p.step(Move.FORWARD, 0, true, 0)
    return request.run_flag == 1 and is_equal_approx(p.feet.z, -0.175)

func test_matching_update_keeps_camera_interpolation_continuous() -> bool:
    var main := preload("res://app/main.tscn").instantiate()
    Engine.get_main_loop().root.add_child(main)
    var player = main.player
    var p := _flight()
    player.enter(p._terrain, Vector3.ZERO, 0, 0, true)
    Input.action_press("move_forward")
    player._physics_process(0.05)
    Input.action_release("move_forward")
    var before: Vector3 = player._previous
    player.correct(player.prediction.seq, player.prediction.feet)
    var ok: bool = player._previous == before and player._smooth == Vector3.ZERO
    main.free()
    return ok

func test_delayed_first_ack_and_continuing_control_use_elapsed_ticks() -> bool:
    var p := _flight()
    # The first of three predicted steps arrived two ticks late. All three
    # belonged to sequence 1. Receiving it does not mean the last step ran.
    for i in 3:
        p.step(Move.FORWARD, 0, true, i * 40)
    p.correct(1, Vector3(0, 0, -0.35), 0xffffffff)
    if p.corrections or not is_equal_approx(p.feet.z, -1.05):
        return false
    p.correct(1, Vector3(0, 0, -1.05), 1)
    if p.corrections:
        return false
    # If the server stayed still, this same anchor must still detect error.
    p.correct(1, Vector3(0, 0, -1.05), 3)
    return p.corrections == 1
