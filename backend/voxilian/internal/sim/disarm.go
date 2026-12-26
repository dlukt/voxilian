package sim

import "github.com/dlukt/voxilian/internal/world"

const (
	disarmSkill    = 406
	holdSpell      = 47
	disarmExertion = 10_000
)

func disarmModifier(gear loadout, touch bool, brawling int) (int, bool) {
	if touch || !gear.armed {
		if brawling < 40 {
			return 0, false
		}
		return brawling - 100, true
	}
	if gear.weapon.Ranged {
		return -90, true
	}
	f, err := WeaponFamilyStatsOf(gear.weapon.Family)
	if err != nil {
		return 0, false
	}
	q, err := WeaponQualityModsOf(gear.weapon.Quality)
	if err != nil {
		return 0, false
	}
	return f.DisarmMod + q.DisarmMod, true
}

// The second (drop) roll uses the same strict threshold with zero agility.
func disarmRoll(rng RNG, skill, agility, modifier int) bool {
	threshold := ((100-agility)*skill/100 + agility + 1 + modifier) / 10
	roll, err := rollBounded(rng, 1, 100)
	return err == nil && roll < threshold
}

func (p *entity) heldAt(tick uint32) bool {
	return p.hold != nil && tick-p.hold.start < p.hold.duration
}

func (e *Engine) disarm(a, b *entity) {
	skill := a.skill(disarmSkill)
	if skill == 0 {
		return
	}
	gear, err := e.loadout(a)
	if err != nil {
		return
	}
	mod, ok := disarmModifier(gear, a.touch != nil, a.skill(450))
	if !ok || !disarmRoll(e.rng, skill, a.combat.Agility, mod) {
		return
	}
	if _, err = e.PlayerApplyExertion(a.id, disarmExertion, false); err != nil {
		return
	}
	if b.mob == nil {
		e.disarmPlayer(a, b, skill, mod)
		return
	}
	if b.heldAt(e.CurrentTick()) {
		return
	}
	seconds := max(2, min(6, (skill+mod-b.mob.slot.profile.Level/2)/10))
	_ = e.routeEffect(a, b, func(target *entity) error {
		e.breakTrance(target)
		target.hold = &timedSpell{source: a.id, spell: SpellProfile{ID: holdSpell, Effect: "hold"}, start: e.CurrentTick(), duration: uint32(seconds * e.tickHz)}
		e.combatEffect(EffectCastResolved, a.id, target, holdSpell, 0)
		return nil
	})
}

func (e *Engine) disarmPlayer(a, b *entity, skill, modifier int) {
	if e.automaticTransfers == nil {
		return
	}
	gear, err := e.loadout(b)
	if err != nil || !gear.armed {
		return
	}
	kind := EquipItem
	if disarmRoll(e.rng, skill, 0, modifier) && e.collision.VolumeFlagsAt(b.position)&world.Arena == 0 {
		keep := e.deathRuntime.KeepItem
		if keep == nil || !keep(gear.weaponItem.ProtoID) {
			kind = DropItem
		}
	}
	// The transfer takes its own victim route and claim. It never needs
	// to replay the attack or retain a pointer into either loadout.
	tr, err := e.BeginItemAction(ItemAction{Kind: kind, Actor: b.id, Item: gear.weaponItem.ID})
	if err != nil {
		return
	}
	if !e.automaticTransfers(tr) {
		_ = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeAborted)
		return
	}
	_, _ = e.PlayerApplyExertion(a.id, 4*disarmExertion, false)
}
