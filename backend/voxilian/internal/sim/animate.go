package sim

import "github.com/dlukt/voxilian/internal/world"

func risenTemplate(draw, p int) (uint16, int) {
	switch {
	case draw < 20:
		return 1039, min(25, max(1, p))
	case draw < 40:
		return 1070, min(50, max(1, p))
	case draw < 60:
		return 1005, min(55, max(1, p))
	case draw < 75:
		return 1053, min(75, max(25, p))
	case draw < 90:
		return 1063, min(85, max(50, p))
	default:
		return 1010, min(99, max(75, p))
	}
}

func (e *Engine) canAnimate(a *entity, body GroundObject, power int) bool {
	if e.automaticChanges == nil || e.population == nil || (e.collision.VolumeFlagsAt(a.position)|e.collision.VolumeFlagsAt(body.Position))&world.NoPK != 0 {
		return false
	}
	// Confirm all reachable templates without consuming the selection roll.
	var proto uint16
	for _, upper := range []int{19, 39, 59, 74, 89, 99} {
		if upper < power/3 {
			continue
		}
		proto, _ = risenTemplate(upper, power)
		if m := e.population.profiles[proto]; m == nil || !m.Hostile() || m.Flags&MobUndead == 0 {
			return false
		}
		if upper >= power {
			break
		}
	}
	return e.canSummon(a, summonSpec{kind: "animate", position: body.Position, proto: proto})
}

func (e *Engine) animate(a *entity, c *pendingCast, body GroundObject) error {
	draw, err := rollBounded(e.rng, c.power/3, c.power)
	if err != nil {
		return err
	}
	proto, level := risenTemplate(draw, c.power)
	bonus, err := rollBounded(e.rng, 25, 50)
	if err != nil {
		return err
	}
	m := e.population.profiles[proto]
	c.risen = &summonSpec{kind: "animate", position: body.Position, proto: proto, level: level, difficulty: m.Difficulty, karma: m.Karma, duration: uint32((c.power/2 + bonus) * 12 * e.tickHz)}
	if err = e.beginCorpseChange(a, c, a.view()); err != nil {
		return err
	}
	// Reserve a population slot but do not expose a combatant until commit.
	e.population.temporary++
	return nil
}

func (e *Engine) releaseRisen(p, owner *entity) {
	s := p.mob.summon
	s.ends, s.kind = 0, "risen"
	p.mob.resetAllegiance(e.CurrentTick())
	if e.canPursue(p, owner) {
		p.mob.ai.target = owner.id
	}
	e.notify(owner.id, "Your control over the risen creature has ended.")
}
