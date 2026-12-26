package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"slices"
)

func apparitionFamily(power int) [4]uint16 {
	switch {
	case power < 35:
		return [4]uint16{1051, 1057, 1058, 1027}
	case power < 66:
		return [4]uint16{1048, 1054, 1058, 1008}
	default:
		return [4]uint16{1062, 1025, 1048, 1054}
	}
}

func apparitionFallback(power, draw int) uint16 {
	row := apparitionFamily(power)
	switch {
	case draw < 5:
		return row[0]
	case draw < 15:
		return row[1]
	case draw < 35:
		return row[2]
	default:
		return row[3]
	}
}

// Check every possible outcome before taking payment. Only actual release
// consumes a draw. Repeated spawns never weight a template more heavily.
func (e *Engine) apparition(a, b *entity, power int, draw bool) (summonSpec, error) {
	spec := summonSpec{kind: "apparition", target: b.id, position: b.position}
	if e.population == nil || (e.collision.VolumeFlagsAt(a.position)|e.collision.VolumeFlagsAt(b.position))&world.NoPK != 0 {
		return spec, ErrActionDenied
	}
	var ids []uint16
	for _, p := range e.nearby(a.position, 20) {
		if p.mob != nil && p.mob.summon == nil && p.mob.hp > 0 && !p.bramble() && p.mob.slot.profile.Hostile() {
			ids = append(ids, p.mob.slot.profile.ID)
		}
	}
	if len(ids) > 0 {
		slices.Sort(ids)
		ids = slices.Compact(ids)
		i := 0
		if draw {
			v, err := rollBounded(e.rng, 0, len(ids)-1)
			if err != nil {
				return spec, err
			}
			i = v
		}
		spec.proto = ids[i]
	} else {
		for _, id := range apparitionFamily(power) {
			if m := e.population.profiles[id]; m == nil || !m.Hostile() {
				return spec, ErrActionDenied
			}
		}
		v := 1
		if draw {
			var err error
			v, err = rollBounded(e.rng, 1, 60)
			if err != nil {
				return spec, err
			}
		}
		spec.proto = apparitionFallback(power, v)
	}
	if !e.canSummon(a, spec) {
		return spec, ErrActionDenied
	}
	return spec, nil
}

func (e *Engine) castApparition(a, b *entity, c *pendingCast) error {
	spec, err := e.apparition(a, b, c.power, true)
	if err != nil {
		return err
	}
	if _, err = e.spawnSummon(a, spec); err != nil {
		return err
	}
	e.combatEffect(EffectCastResolved, a.id, b, c.spell.ID, c.power)
	return nil
}
