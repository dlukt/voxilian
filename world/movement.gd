extends RefCounted

const Terrain := preload("res://world/terrain.gd")
# Opcode 102 heldDirs and the yaw convention of §5.3.2.
const FORWARD := 1
const BACK := 2
const LEFT := 4
const RIGHT := 8
const TURN := 4096
const TICKS := 20
const WALK := 3.5
const RUN := 7.0

static func step(terrain: Terrain, at: Vector3, held: int, yaw: int, running: bool) -> Vector3:
    var forward := int(bool(held & FORWARD)) - int(bool(held & BACK))
    var right := int(bool(held & RIGHT)) - int(bool(held & LEFT))
    if forward == 0 and right == 0:
        return at
    var angle := yaw * TAU / TURN
    var direction := Vector3(right * cos(angle) + forward * sin(angle), 0,
        right * sin(angle) - forward * cos(angle)).normalized()
    var distance := (RUN if running else WALK) / TICKS
    var steps := ceili(distance / 0.25)
    var stride := direction * (distance / steps)
    for i in steps:
        if terrain.block_at(at + stride) != 0:
            break
        at += stride
    return at
