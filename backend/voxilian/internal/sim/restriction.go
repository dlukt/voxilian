package sim

import "github.com/dlukt/voxilian/internal/world"

func (e *Engine) hostileFieldAllowed(p *entity) bool {
	flags := e.collision.VolumeFlagsAt(p.position)
	if p.mob != nil {
		return flags&(world.NoCombat|world.NoMobCombat) == 0
	}
	return flags&(world.NoPK|world.NoCombat) == 0 && (flags&(world.KillZone|world.Arena) != 0 || PKEligible(p.vitals.BaseMaxHP, p.durable.Flags))
}

// Disruptive fields do not need a selected victim. Check the caster
// here and enforce protected boundaries again at each affected actor.
func (e *Engine) checkHostileField(p *entity, s SpellProfile) (bool, error) {
	flags := e.collision.VolumeFlagsAt(p.position)
	if !s.Harmful || s.Target != "room" || !e.hostileFieldAllowed(p) || s.Effect == "silence" && flags&world.Arena != 0 {
		return false, ErrActionDenied
	}
	unlawful := s.Outlaw && flags&(world.KillZone|world.Arena) == 0
	if unlawful && p.durable.Flags&(FlagSafetyOff|FlagOutlaw|FlagMurderer) == 0 {
		return false, ErrActionDenied
	}
	return unlawful, nil
}

func (e *Engine) magicBlocked(p *entity, power int) bool {
	if len(e.areas.cells[p.cell]) == 0 || !e.hostileFieldAllowed(p) {
		return false
	}
	bane := e.songPower(p, "spellbane", 0)
	if bane > power {
		return true
	}
	if p.mob != nil && p.mob.slot.profile.Flags&MobUnsilenceable != 0 {
		return false
	}
	return bane != 0 && p.mob != nil || e.roomAt(p, "silence") != nil
}

func (e *Engine) castSilence(a *entity, c *pendingCast) error {
	if _, err := e.startChannel(a, c); err != nil {
		return err
	}
	if old := e.songAt(a); old != nil {
		roll, _ := rollBounded(e.rng, c.power/2, c.power)
		if roll > old.amount {
			e.endArea(old)
		}
	}
	return nil
}

func (e *Engine) disruptAttack(a *entity) {
	if field := e.channel(a.id); field != nil && field.spell.Effect == "silence" && a.trance == nil {
		delete(a.conditions, "mana_focus")
		return
	}
	e.disruptAction(a)
}
