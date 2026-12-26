package sim

import (
	"bytes"
	"encoding/json"
	"slices"
)

// forgetState shadows the temporary effect. Suppression never edits
// the underlying learned percentages or changes their learn-point cost.
type forgetState struct {
	UntilMS   int64        `json:"until_ms"`
	Abilities []AbilityRef `json:"abilities"`
}

func (e *Engine) recoverForget(d *PlayerDurableState) (*forgetState, error) {
	if !bytes.Contains(d.Advancement, []byte(`"forget"`)) {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(d.Advancement, &fields) != nil {
		return nil, ErrInvalidAdvancement
	}
	value, ok := fields["forget"]
	if !ok {
		return nil, nil
	}
	var effect forgetState
	if json.Unmarshal(value, &effect) != nil || effect.UntilMS <= 0 || len(effect.Abilities) == 0 || len(effect.Abilities) > 5 || e.progression.NowMS == nil {
		return nil, ErrInvalidAdvancement
	}
	for _, ref := range effect.Abilities {
		if ref.ID == 0 {
			return nil, ErrInvalidAdvancement
		}
	}
	if e.progression.NowMS() >= effect.UntilMS {
		delete(fields, "forget")
		d.Advancement, _ = json.Marshal(fields)
		return nil, nil
	}
	return &effect, nil
}

func (p *entity) suppressed() []AbilityRef {
	if p.forget == nil {
		return nil
	}
	return slices.Clone(p.forget.Abilities)
}
func (p *entity) forgotten(ref AbilityRef) bool {
	return p.forget != nil && slices.Contains(p.forget.Abilities, ref)
}
func (p *entity) spell(id uint16) int {
	if p.durable == nil || p.forgotten(AbilityRef{ID: id, Spell: true}) {
		return 0
	}
	return abilityOf(p.durable.Spells, id)
}

// An expired timestamp is self-invalidating in PG. The cleanup of
// the inert JSON member can join a later ordinary snapshot.
func (e *Engine) stepForget(p *entity) {
	if p.forget == nil || p.portalInFlight || p.lifeState != PlayerLifeAlive || e.progression.NowMS() < p.forget.UntilMS {
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(p.durable.Advancement, &fields) != nil {
		return
	}
	delete(fields, "forget")
	p.durable.Advancement, _ = json.Marshal(fields)
	p.forget = nil
	if e.progression.Changed != nil {
		e.progression.Changed(p.view())
	}
}

type forgetApplication struct {
	origin CastOrigin
	state  forgetState
	caster EntityID
	spell  uint16
}

func (e *Engine) canForget(p *entity) bool {
	return e.progression.enabled() && p.forget == nil && !p.portalInFlight && p.durable != nil && len(p.durable.Spells)+len(p.durable.Skills) > 0
}

func (e *Engine) beginForget(caster, target *entity, c *pendingCast) error {
	if !e.canForget(target) {
		return ErrActionDenied
	}
	jitter, err := rollBounded(e.rng, -60000, 60000)
	if err != nil {
		return err
	}
	until, ok := checkedAdd(e.progression.NowMS(), int64(60000+787*c.power+jitter))
	if !ok || until <= 0 {
		return ErrInvalidAdvancement
	}
	effect := forgetState{UntilMS: until}
	spells, skills := target.durable.Spells, target.durable.Skills
	for remaining := c.power; remaining > 0; remaining -= 24 {
		spell := len(spells) > 0
		if spell && len(skills) > 0 {
			which, _ := rollBounded(e.rng, 1, 2)
			spell = which == 1
		}
		pool := skills
		if spell {
			pool = spells
		}
		index, _ := rollBounded(e.rng, 0, len(pool)-1)
		ref := AbilityRef{uint16(pool[index].ID), spell}
		if !slices.Contains(effect.Abilities, ref) {
			effect.Abilities = append(effect.Abilities, ref)
		}
	}
	after := target.view()
	var fields map[string]json.RawMessage
	if json.Unmarshal(after.Durable.Advancement, &fields) != nil || fields == nil {
		return ErrInvalidAdvancement
	}
	fields["forget"], err = json.Marshal(effect)
	if err != nil {
		return err
	}
	after.Durable.Advancement, err = json.Marshal(fields)
	if err != nil {
		return err
	}
	after.Suppressed = slices.Clone(effect.Abilities)
	if err = e.submitGain(target, after); err != nil {
		return err
	}
	target.change.forget = &forgetApplication{state: effect, caster: caster.id, spell: c.spell.ID, origin: c.origin}
	return nil
}

// Correlated application follows the target's durable commit. A stale
// caster can neither receive training nor interrupt the installation.
func (e *Engine) finishForget(p *entity, app *forgetApplication) {
	if p.trance != nil && p.forgotten(AbilityRef{ID: p.trance.spell.ID, Spell: true}) {
		e.breakTrance(p)
	}
	e.combatEffect(EffectCastResolved, app.caster, p, app.spell, 0)
	if a, err := e.combatPlayer(app.caster); err == nil && app.origin != OriginItem {
		e.train(a, practiceUse{ref: AbilityRef{ID: app.spell, Spell: true}})
	}
}

// An early dispel cannot rely on the persisted timestamp expiring.
// Publish restored abilities only after the durable shadow is replaced.
func (e *Engine) releaseForget(p *entity) bool {
	if p.forget == nil || p.portalInFlight || !e.progression.enabled() {
		return false
	}
	after := p.view()
	var fields map[string]json.RawMessage
	if json.Unmarshal(after.Durable.Advancement, &fields) != nil || fields["forget"] == nil {
		return false
	}
	delete(fields, "forget")
	after.Durable.Advancement, _ = json.Marshal(fields)
	after.Suppressed = nil
	if err := e.submitGain(p, after); err != nil {
		return false
	}
	p.change.clearForget = true
	return true
}
