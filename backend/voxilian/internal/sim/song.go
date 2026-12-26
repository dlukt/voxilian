package sim

import "slices"

const (
	fineLuteID = 3052
	luteID     = 3055
)

func (p *entity) instrument() int {
	if p.durable == nil {
		return 0
	}
	best := 0
	for _, item := range p.durable.Items {
		if item.Slot != "pack" || item.Qty < 1 {
			continue
		}
		switch item.ProtoID {
		case fineLuteID:
			return 30
		case luteID:
			best = 20
		}
	}
	return best
}

func (s SpellProfile) song() bool {
	switch s.Effect {
	case "crystalize_mana", "spellbane", "jig", "mana_convergence", "warp_time", "mirth", "melancholy", "invigorate", "restorate", "rejuvenate":
		return true
	}
	return false
}

func (s SpellProfile) volume(power int) int {
	if s.DrainMS <= 0 || s.Drain < 1 || s.Drain > 65535 {
		return 0
	}
	return max(1, power*s.Drain*1000/s.DrainMS)
}

func (e *Engine) songAt(p *entity) *areaSpell {
	var best *areaSpell
	for _, a := range e.areas.cells[p.cell] {
		if a.spell.song() && (best == nil || a.amount > best.amount) && e.covers(a, p) {
			best = a
		}
	}
	return best
}

func (e *Engine) songPower(p *entity, key string, fallback int) int {
	if song := e.songAt(p); song != nil && song.spell.Effect == key {
		return song.power
	}
	return fallback
}

func (e *Engine) canPerform(p *entity, s SpellProfile, power int) bool {
	if s.Effect == "crystalize_mana" && !e.crystalReady(s) {
		return false
	}
	if s.School != 6 || s.Target != "room" || s.Hinders != 0 || s.Duration != 0 || p.instrument() == 0 || !e.areaReady(p, s) {
		return false
	}
	volume := s.volume(power)
	old := e.songAt(p)
	return volume > 0 && (old == nil || volume > old.amount)
}

func (e *Engine) performSong(p *entity, c *pendingCast) error {
	if !e.canPerform(p, c.spell, c.power) {
		return ErrActionDenied
	}
	song, err := e.startChannel(p, c)
	if err != nil {
		return err
	}
	song.amount = c.spell.volume(c.power)
	// Install first. A failed release must not silence an existing song.
	for _, old := range slices.Clone(e.areas.cells[p.cell]) {
		if old != song && old.spell.song() && e.inArea(old, p) {
			e.endArea(old)
		}
	}
	e.welcomeListeners(p, song)
	return nil
}

func (p *entity) wearsJalaNecklace() bool {
	if p.conditions["morph"] != nil {
		return false
	}
	if p.durable == nil {
		return false
	}
	for _, item := range p.durable.Items {
		if item.ProtoID == 2522 && item.Slot == "neck" && item.Qty == 1 {
			return true
		}
	}
	return false
}

// Only ordinary movement, physical attacks and damage use this
// exception. Rest, incapacitation, death and another cast still stop
// the channel. The necklace cannot protect an unrelated trance.
func (e *Engine) disruptAction(p *entity) {
	if a := e.channel(p.id); a != nil && a.spell.song() && p.wearsJalaNecklace() && p.trance == nil {
		delete(p.conditions, "mana_focus")
		return
	}
	e.breakTrance(p)
}
