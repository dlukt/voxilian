package sim

type songListener struct {
	area     *areaSpell
	affected bool
}

// Entry is a single event. Holding position for more owner ticks or
// taking additional swings in the song does not retry the roll.
func (e *Engine) updateListener(p *entity) {
	song := e.songAt(p)
	if p.listener.area == song {
		return
	}
	p.listener = songListener{area: song}
	if song == nil {
		return
	}
	switch song.spell.Effect {
	case "jig":
		if song.source != p.id {
			e.combatEffect(EffectCastResolved, song.source, p, song.spell.ID, 0)
		}
	case "mirth", "melancholy":
		draw, err := RollD100(e.rng)
		p.listener.affected = err == nil && draw < song.power
	}
}

func (e *Engine) welcomeListeners(p *entity, song *areaSpell) {
	for _, b := range e.nearby(song.center, float64(song.radius)) {
		if !b.isPlayer || b.lifeState != PlayerLifeAlive || b.changeError() != nil {
			continue
		}
		_ = e.routeEffect(p, b, func(target *entity) error {
			e.updateListener(target)
			return nil
		})
	}
}

func (e *Engine) moodBoost(a, b *entity) bool {
	s := a.listener.area
	if s == nil || !a.listener.affected || e.songAt(a) != s {
		return false
	}
	return s.spell.Effect == "mirth" && b.karma() < 0 || s.spell.Effect == "melancholy" && b.karma() > 0
}

func (e *Engine) jigAt(p *entity) *areaSpell {
	if song := e.songAt(p); song != nil && song.spell.Effect == "jig" {
		return song
	}
	return nil
}

func (e *Engine) preventsMobCombat(p *entity) bool {
	return e.jigAt(p) != nil || e.roomAt(p, "truce") != nil
}
