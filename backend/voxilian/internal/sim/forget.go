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
