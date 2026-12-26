package sim

import "slices"

type recentDefiles struct {
	victims []CharacterID
	pending map[CharacterID]bool
}

func (e *Engine) canDefile(a *entity, body GroundObject) bool {
	return e.automaticChanges != nil && body.WasGood && a.vitals.Mana < 3*a.vitals.MaxMana && !e.ground.defiles.pending[body.Victim]
}

func (e *Engine) defile(a *entity, c *pendingCast, body GroundObject) error {
	after := a.view()
	v, _, err := GainMana(a.vitals, 10+c.power/3, false)
	if err != nil {
		return err
	}
	after.Status.Vitals = v
	d := &e.ground.defiles
	if !slices.Contains(d.victims, body.Victim) {
		state, err := DecodeAdvancement(a.durable.Advancement)
		if err != nil {
			return err
		}
		karma := a.karma()
		act := -min(max(karma, -karma), c.power+1)
		if delta := karmaDelta(karma, act, 4, false); delta != 0 {
			after.Durable.Karma = state.addKarma(a.durable.Karma, delta)
			after.Durable.Advancement, err = state.Encode()
			if err != nil {
				return err
			}
		}
		c.defiled = body.Victim
	}
	if err = e.beginCorpseChange(a, c, after); err != nil {
		return err
	}
	if c.defiled != 0 {
		if d.pending == nil {
			d.pending = make(map[CharacterID]bool)
		}
		d.pending[c.defiled] = true
	}
	return nil
}

func (d *recentDefiles) finish(victim CharacterID, committed bool) {
	delete(d.pending, victim)
	if !committed {
		return
	}
	if len(d.victims) == 5 {
		d.victims = slices.Delete(d.victims, 0, 1)
	}
	d.victims = append(d.victims, victim)
}
