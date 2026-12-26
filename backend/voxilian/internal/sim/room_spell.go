package sim

import "github.com/dlukt/voxilian/internal/world"

// A duration uses inclusive rolls in the given unit. Fixed fields
// take no random draw. Never sample during the admission checks.
type fieldDuration struct{ low, high, unit int }

func (s SpellProfile) finiteField(p int) fieldDuration {
	switch s.Effect {
	case "heat":
		return fixedSeconds(300)
	case "sandstorm":
		return fixedSeconds(80 + p)
	case "winds":
		return fieldDuration{60000, 60000 + p*1000, 1}
	case "death_link":
		return fieldDuration{71 + p, 100 + p, 1000}
	case "truce":
		return halfToFull((20+p)*1000, 1)
	case "darkness":
		return halfToFull((30+2*p)*1000, 1)
	case "light", "martyrs_battleground", "qorbane", "shalillebane":
		return halfToFull((45+3*p)*1000, 1)
	case "antimagic_aura":
		return halfToFull(60+p, 1000)
	case "killing_fields":
		return fixedSeconds(50 + p)
	case "forces_of_light":
		return fixedSeconds(6 * (p/3 + 1))
	}
	return fieldDuration{}
}
func fixedSeconds(n int) fieldDuration     { return fieldDuration{n, n, 1000} }
func halfToFull(n, unit int) fieldDuration { return fieldDuration{n / 2, n, unit} }
func (e *Engine) castField(p *entity, c *pendingCast, duration fieldDuration) error {
	ms := c.spell.Duration * 1000
	if ms == 0 {
		n := duration.low
		if duration.high != n {
			var err error
			n, err = rollBounded(e.rng, n, duration.high)
			if err != nil {
				return err
			}
		}
		ms = n * duration.unit
	}
	f, err := e.startArea(p, c, ms)
	if err != nil {
		return err
	}
	e.combatEffect(EffectCastResolved, p.id, p, c.spell.ID, c.power)
	if c.spell.Effect == "heat" || c.spell.Effect == "sandstorm" {
		e.startWeather(f)
	}
	return nil
}

func (e *Engine) mobChanceBase(p *entity, base int) int {
	if e.roomAt(p, "antimagic_aura") != nil {
		base = base * 3 / 2
	}
	if t := p.condition("mana_bomb", e.CurrentTick()); t != nil {
		base += t.amount
	}
	return base
}

// Resolve only after a successful release. Do not retry a skipped
// reaction or let the hit itself count as a spell cast.
func (e *Engine) schoolFeedback(p *entity, s SpellProfile) {
	var key string
	var tag ResistanceTag
	switch s.School {
	case 1:
		key, tag = "shalillebane", ResistSpellUnholy
	case 2:
		key, tag = "qorbane", ResistSpellHoly
	default:
		return
	}
	field := e.roomAt(p, key)
	if field == nil || s.Level < 1 || s.Level > maxSpellLevel {
		return
	}
	a, err := e.combatPlayer(field.source)
	if err != nil {
		return
	}
	if _, err = e.combatTarget(p.id); err != nil {
		return
	}
	check, err := e.checkTarget(a, p, TargetCheck{Magic: true, Hostile: true, Reach: field.radius})
	if err != nil || !check.ClearSight {
		return
	}
	roll, err := rollBounded(e.rng, 8, 12)
	if err != nil {
		return
	}
	raw := field.power * s.Level * roll / 300
	if raw == 0 {
		return
	}
	hit := pendingCast{spell: field.spell, power: field.power, unlawful: check.Unlawful}
	_, _ = e.areaHit(a, p, &hit, raw, DamageSignature{Spell: uint32(ResistSpellAll | tag)})
}

func (e *Engine) canTruce(p *entity, s SpellProfile) bool {
	flags := e.collision.VolumeFlagsAt(p.position)
	if flags&(world.NoCombat|world.NoMobCombat|world.Arena) != 0 || e.preventsMobCombat(p) {
		return false
	}
	pk := PKEligible(p.vitals.BaseMaxHP, p.durable.Flags)
	mobNeeded := flags&world.NoPK != 0
	if pk && !mobNeeded {
		return true
	}
	for _, b := range e.nearby(p.position, float64(s.areaRadius())) {
		if b == p || !e.clearSight(p.position, b.position, distanceSquared(p.position, b.position)) || e.collision.VolumeFlagsAt(b.position)&world.NoMagic != 0 {
			continue
		}
		if !pk && b.isPlayer && b.aggressorUntil > e.elapsedTicks {
			return false
		}
		if b.mob != nil && b.mob.hp > 0 && b.mob.slot.profile.Hostile() && b.mob.slot.profile.Flags&(MobIllusion|MobRevenant|MobNoAdvancement) == 0 {
			mobNeeded = false
		}
	}
	return !mobNeeded
}
func (e *Engine) markAggression(a, b *entity) {
	if a != b && a.isPlayer && b.isPlayer {
		a.aggressorUntil = e.elapsedTicks + uint64(e.tickHz*15*60)
	}
}
