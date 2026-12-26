package sim

import "slices"

type ritualHelper struct {
	id    EntityID
	power int
}

func (s SpellProfile) gearRitual() bool {
	return s.Effect == "bond" || s.Effect == "blood_inheritance"
}

// A private gear target opens a circle. Self-targeting without an
// item can only join an existing one. Pin the claim as well as the
// ground entity so an interrupted circle cannot redirect a paid cast.
func (e *Engine) checkGearCircle(p *entity, c *pendingCast) error {
	s := c.spell
	if s.Target != "equipment" || s.Harmful || c.target != p.id || e.automaticTransfers == nil || e.magicBlocked(p, c.power) {
		return ErrActionDenied
	}
	if c.item != 0 {
		t, err := e.heldEquipment(p, c.item)
		if err != nil || !t.ritualReady(s.Effect) {
			return ErrActionDenied
		}
	}
	id := e.selectPrism(p, s, c)
	if id == 0 {
		return ErrActionDenied
	}
	c.prism, c.claim = id, e.ground.claims[id]
	return nil
}

func (c *pendingCast) acceptsCircle(id EntityID, r *ritual) bool {
	if c.prism != 0 && c.prism != id {
		return false
	}
	if c.item != 0 {
		return r == nil
	}
	return r != nil && r.leader != 0 && (c.claim == 0 || c.claim == r.claim)
}

func (r *ritual) stillHeld(p *entity) bool {
	return p.durable != nil && slices.ContainsFunc(p.durable.Items, func(it PlayerInventoryItemState) bool { return it.ID == r.gear })
}

func (e *Engine) settleGearCircle(r *ritual, owner *entity) error {
	if owner.id != r.leader || r.gear <= 0 {
		return ErrActionDenied
	}
	target, err := e.heldEquipment(owner, r.gear)
	if err != nil {
		return err
	}
	c := &pendingCast{spell: r.spell, power: r.members[0].power, item: r.gear, equipment: target}
	if err = e.castEquipment(owner, c); err != nil {
		return err
	}
	t := e.transfers[owner.change.transfer]
	for _, a := range r.members[1:] {
		t.helpers = append(t.helpers, ritualHelper{id: a.source, power: a.power})
	}
	return nil
}
