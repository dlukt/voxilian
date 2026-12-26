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
	case "invigorate", "restorate", "rejuvenate":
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
	return nil
}
