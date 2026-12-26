package sim

const neutralLight = 164

func (e *Engine) roomLight(p *entity) int {
	level := neutralLight
	if f := e.roomAt(p, "light"); f != nil {
		level += 25 + f.power
	}
	if f := e.roomAt(p, "darkness"); f != nil {
		level -= 25 + f.power
	}
	return min(255, max(0, level))
}

func (e *Engine) personalLight(p *entity) int {
	level := 0
	if ward := p.condition("night_vision", e.CurrentTick()); ward != nil {
		level = ward.amount
	}
	if p.durable == nil || p.morph(e.CurrentTick()) != nil {
		return level
	}
	if jig := e.jigAt(p); jig != nil && jig.source != p.id {
		return level
	}
	for _, it := range p.durable.Items {
		if it.Slot == "hand" && it.Hits > 0 && !e.expired(it) {
			if glow, ok := e.gearEffect(it, "glow"); ok {
				return max(level, glow.Power)
			}
		}
	}
	return level
}

func (e *Engine) defenderLoadout(attacker, defender *entity) (loadout, error) {
	l, err := e.loadout(defender)
	if err != nil {
		return loadout{}, err
	}
	if shadow := defender.condition("shadow_form", e.CurrentTick()); shadow != nil {
		level := e.roomLight(defender) + e.personalLight(attacker)
		// Adjust the neutral bonus before the total defense is bounded.
		bonus := min(150, max(10, 30+neutralLight-level))
		if bonus != shadow.amount {
			l.defense = append(l.defense, DefenseModifier{DefensePower: bonus - shadow.amount})
		}
	}
	return l, nil
}

// Perception has a neutral zero value and is never part of a save.
type Perception struct {
	LightDelta int16
	Effects    uint8
}

func (s Perception) Light() int { return min(255, max(0, neutralLight+int(s.LightDelta))) }

// PerceptionObserver is optional on the vitals sink. Keep HUD-only
// changes separate from the durable vitals dirty signal.
type PerceptionObserver interface {
	OnPerception(EntityID, Perception, Perception)
}

const (
	visualBlind uint8 = 1 << iota
	visualJig
	visualFlash
	visualWind
	visualSand
	visualHeat
)

func (e *Engine) perceive(p *entity) Perception {
	if p.lifeState != PlayerLifeAlive {
		return Perception{}
	}
	level := min(255, e.roomLight(p)+e.personalLight(p))
	out := Perception{LightDelta: int16(level - neutralLight)}
	if f, _, _ := e.weatherAt(p, "sandstorm"); f != nil {
		out.Effects |= visualSand
	}
	if f, _, _ := e.weatherAt(p, "heat"); f != nil {
		out.Effects |= visualHeat
	}
	if e.roomAt(p, "winds") != nil {
		out.Effects |= visualWind
	}
	if p.flashUntil > e.elapsedTicks {
		out.Effects |= visualFlash
	}
	if p.blinded(e.CurrentTick()) {
		out.Effects |= visualBlind
	}
	if song := e.jigAt(p); song != nil && song.source != p.id {
		out.Effects |= visualJig
	}
	return out
}
func (e *Engine) updatePerception(p *entity) {
	e.updateAppearance(p)
	if !p.recheckLight && p.flashUntil <= e.elapsedTicks && p.perception == (Perception{}) && len(e.areas.cells[p.cell]) == 0 && len(p.conditions) == 0 {
		return
	}
	e.refreshPerception(p)
}

// An equipment commit can introduce light on an otherwise idle player.
// A form or death can temporarily hide it until the last condition ends.
func (e *Engine) refreshPerception(p *entity) {
	p.recheckLight = p.lifeState != PlayerLifeAlive || p.morph(e.CurrentTick()) != nil
	next := e.perceive(p)
	if prev := p.perception; next != prev {
		p.perception = next
		if sink, ok := e.vitalsObs.(PerceptionObserver); ok {
			sink.OnPerception(p.id, prev, next)
		}
	}
}
