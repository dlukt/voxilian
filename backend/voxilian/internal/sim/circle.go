package sim

import "github.com/dlukt/voxilian/internal/world"

const (
	cowProto        = 1009
	twinProto       = 1021
	reflectionProto = 1049
)

// Only player spells count toward the local admission limits. The
// independently triggered Revenant still uses the global slot budget.
func (e *Engine) canSummon(p *entity, s summonSpec) bool {
	if !e.summonReady(p, s) || (e.collision.VolumeFlagsAt(s.position)|e.collision.VolumeFlagsAt(p.position))&(world.NoMagic|world.NoCombat|world.NoMobCombat) != 0 {
		return false
	}
	maxCount, limit := 25, 25
	switch s.kind {
	case "summon_cow":
		limit = 5
	case "reflection":
		limit = 10
	case "evil_twin":
		limit = 0
	case "apparition":
		maxCount = 15
	}
	monsters, summoned, same := 0, 0, 0
	for _, b := range e.nearby(p.position, 20) {
		if b.mob == nil || !b.mob.slot.profile.Hostile() || b.mob.hp <= 0 || b.bramble() {
			continue
		}
		monsters++
		if b.mob.summon != nil {
			summoned++
		}
		if b.mob.slot.profile.ID == s.proto {
			same++
		}
		if monsters > maxCount || summoned > 18 || same > limit {
			return false
		}
	}
	return true
}

func cowAt(p *entity) summonSpec {
	return summonSpec{kind: "summon_cow", proto: cowProto, position: p.position}
}
