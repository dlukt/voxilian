extends RefCounted

const Replay := preload("res://net/replay.gd")

func test_replay_can_interrupt_then_repeat_the_same_timeline() -> bool:
    var replay := Replay.new()
    replay.start()
    for tick in 20:
        replay.advance()
    if replay.session.world != null or replay.session.loaded_chunks() != 80:
        return false
    replay.stop()
    if replay.session.world != null or replay.session.loaded_chunks() != 0:
        return false
    var first := []
    for run in 2:
        replay.start()
        var path := []
        for tick in 160:
            replay.advance()
            var world = replay.session.world
            if (world == null) != (tick < 48):
                return false
            if world != null and world.entities.has(3):
                path.append(world.entities[3].pos)
        var world = replay.session.world
        if (replay.status != Replay.Status.COMPLETE or world.entities.has(3)
                or world.stats[1][2].value != 19 or world.inventory[5].qty != 500
                or path.is_empty() or path.front().x >= 0 or path.back().x <= 0):
            return false
        if run == 0:
            first = path
        elif first != path:
            return false
    return true
