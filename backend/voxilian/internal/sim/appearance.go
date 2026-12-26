package sim

// Appearance stays server-side. Only the result of Project belongs
// on a viewer's connection. In particular karma never crosses the wire.
type Appearance struct {
	Override VisualState
	Karma    int
	Senses   uint8
	Hidden   bool
}
type VisualState struct {
	Flags uint8
	Proto uint16
	Kind  uint8
}

const (
	drawHidden uint8 = 1 << iota
	drawDetected
	drawEvil
	drawGood
	drawAnonymous
	drawFeign
	drawDisguise
	drawMorph
)

func (p *entity) look(tick uint32) Appearance {
	if p.durable == nil && p.mob == nil {
		return Appearance{}
	}
	v := Appearance{Karma: p.karma()}
	if p.mob != nil && p.mob.summon != nil && p.mob.summon.original != 0 {
		v.Override.Kind = KindPlayer
	}
	if len(p.conditions) == 0 || p.lifeState != PlayerLifeAlive {
		return v
	}
	v.Hidden = p.condition("invisibility", tick) != nil || p.condition("fade", tick) != nil
	if m := p.morph(tick); m != nil {
		v.Override = VisualState{Flags: drawMorph, Proto: m.ID, Kind: KindHostile}
	}
	if f := p.condition("illusionary_form", tick); f != nil {
		v.Override = VisualState{Flags: drawDisguise, Proto: uint16(f.amount), Kind: KindHostile}
	}
	if p.condition("feign_death", tick) != nil {
		v.Override = VisualState{Flags: drawFeign, Kind: KindCorpse}
	}
	if p.condition("anonymity", tick) != nil {
		v.Override.Flags |= drawAnonymous
	}
	if p.condition("detect_invisible", tick) != nil {
		v.Senses |= drawDetected
	}
	if p.condition("detect_good", tick) != nil {
		v.Senses |= drawGood
	}
	if p.condition("detect_evil", tick) != nil {
		v.Senses |= drawEvil
	}
	return v
}

// Project never changes eligibility for targeting or interest management.
func (v Appearance) Project(subject Appearance, kind uint8) VisualState {
	out := subject.Override
	if subject.Hidden {
		if v.Senses&drawDetected != 0 {
			out.Flags |= drawDetected
		} else {
			out.Flags |= drawHidden
		}
	}
	switch {
	case v.Karma > 0 && v.Senses&drawEvil != 0 && subject.Karma < -10 && (kind == KindPlayer || subject.Karma < -v.Karma):
		out.Flags |= drawEvil
	case v.Karma < 0 && v.Senses&drawGood != 0 && subject.Karma > 10 && (kind == KindPlayer || subject.Karma > -v.Karma):
		out.Flags |= drawGood
	}
	return out
}

// AppearanceObserver optionally shares the movement queue. A rejected
// update is re-evaluated next tick against the last admitted state.
type AppearanceObserver interface {
	OnAppearance(EntityID, Appearance) bool
}

func (e *Engine) updateAppearance(p *entity) {
	next := p.look(e.CurrentTick())
	if next == p.appearance {
		return
	}
	if sink, ok := e.movement.(AppearanceObserver); !ok || sink.OnAppearance(p.id, next) {
		p.appearance = next
	}
}
