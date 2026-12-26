package sim

import (
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

const prismItem = 3103
const prismReach = 8
const prismSides = 3

type ritual struct {
	leader  EntityID
	gear    int64
	target  EntityID
	prism   EntityID
	claim   OpID
	spell   SpellProfile
	members []*areaSpell
	charge  int
}

func (s SpellProfile) ritualGoal() int {
	switch s.Effect {
	case "shadow_rift":
		return 1500
	case "hunt":
		return 5000
	case "blood_inheritance":
		return 3000
	case "bond":
		return 6000
	case "summon_cow":
		return 2250000
	}
	return 0
}

func (e *Engine) prismFor(p *entity, s SpellProfile) EntityID {
	return e.selectPrism(p, s, nil)
}

func (e *Engine) selectPrism(p *entity, s SpellProfile, c *pendingCast) EntityID {
	if s.ritualGoal() == 0 || s.Duration != 0 || s.Drain != 1 || s.DrainMS != 1000 || !e.areaReady(p, s) {
		return 0
	}
	var at int64
	if e.deathRuntime.NowSeconds != nil {
		at = e.deathRuntime.NowSeconds()
	}
	var best EntityID
	var dist float64
	for _, cell := range areaCells(p.position, prismReach) {
		for id := range e.ground.cells[cell] {
			item := e.ground.objects[id]
			if item.Item.ProtoID != prismItem || item.Item.Qty != 1 || e.collision.VolumeFlagsAt(item.Position)&world.NoMagic != 0 || !e.mayPickUp(p, item, prismReach, at) {
				continue
			}
			if s.Effect == "shadow_rift" && (!e.legalTransit(p.position) || !e.riftReady(item)) {
				continue
			}
			r := e.rituals[id]
			if c != nil && !c.acceptsCircle(id, r) {
				continue
			}
			if r != nil {
				if r.target == p.id || r.spell.ID != s.ID || len(r.members) >= prismSides || e.ground.claims[id] != r.claim {
					continue
				}
			} else if e.ground.claims[id] != 0 {
				continue
			}
			d := distanceSquared(p.position, item.Position)
			if best == 0 || d < dist || d == dist && id < best {
				best, dist = id, d
			}
		}
	}
	return best
}

func (e *Engine) joinRitual(p *entity, c *pendingCast) error {
	id := c.prism
	if c.spell.gearRitual() {
		if id == 0 || e.ground.claims[id] != c.claim || !c.acceptsCircle(id, e.rituals[id]) {
			return ErrActionDenied
		}
	} else {
		id = e.prismFor(p, c.spell)
	}
	if id == 0 {
		return ErrActionDenied
	}
	r := e.rituals[id]
	if r == nil {
		claim, err := e.nextOperation()
		if err != nil {
			return err
		}
		r = &ritual{prism: id, claim: claim, spell: c.spell}
		if c.spell.gearRitual() {
			r.leader, r.gear = p.id, c.item
		}
	}
	if c.spell.Effect == "hunt" {
		if c.choice != nil {
			target := e.namedPlayer(c.choice.answer)
			if target == nil || target == p || r.target != 0 && r.target != target.id {
				return ErrActionDenied
			}
			r.target = target.id
		}
		if r.target == p.id || e.quarry(r.target) == nil {
			return ErrActionDenied
		}
	}
	a, err := e.startChannel(p, c)
	if err != nil {
		return err
	}
	if e.rituals == nil {
		e.rituals = make(map[EntityID]*ritual)
	}
	e.ground.claims[id] = r.claim
	e.rituals[id] = r
	a.ritual = r
	r.members = append(r.members, a)
	r.charge += c.power / 2
	e.notify(p.id, "You begin channeling through the prism.")
	return nil
}

func (e *Engine) leaveRitual(a *areaSpell) {
	r := a.ritual
	if r == nil {
		return
	}
	a.ritual = nil
	r.members = slices.DeleteFunc(r.members, func(m *areaSpell) bool { return m == a })
	if a.source == r.leader && a.period != 0 {
		for _, other := range slices.Clone(r.members) {
			e.endArea(other)
		}
	}
	if len(r.members) == 0 {
		delete(e.rituals, r.prism)
		if e.ground.claims[r.prism] == r.claim {
			delete(e.ground.claims, r.prism)
		}
	}
}

func (e *Engine) ritualContact(a *areaSpell, p *entity) bool {
	r := a.ritual
	if r.leader == p.id && !r.stillHeld(p) {
		return false
	}
	if r.spell.Effect == "hunt" && e.quarry(r.target) == nil {
		return false
	}
	item, ok := e.ground.objects[r.prism]
	return ok && e.ground.claims[r.prism] == r.claim && e.collision.VolumeFlagsAt(item.Position)&world.NoMagic == 0 && e.mayPickUp(p, item, prismReach, max(0, e.equipmentNow()))
}

// Wait until every due debit for the current tick has run. The same
// circle cannot both lose its last contributor and release this tick.
func (e *Engine) stepRituals() {
	for _, id := range slices.Sorted(maps.Keys(e.rituals)) {
		r := e.rituals[id]
		if len(r.members) != prismSides || r.charge < r.spell.ritualGoal() {
			continue
		}
		var players []*entity
		for _, a := range r.members {
			p, err := e.combatPlayer(a.source)
			if err != nil || a.suspended || !e.ritualContact(a, p) {
				break
			}
			players = append(players, p)
		}
		if len(players) != prismSides {
			continue
		}
		err := e.resolveRitual(r, players)
		members := slices.Clone(r.members)
		for _, a := range members {
			a.period = 0
			e.endArea(a)
		}
		if err == nil && r.leader != 0 {
			continue
		}
		for i, p := range players {
			e.finishRelease(p, &pendingCast{spell: r.spell, power: members[i].power}, err == nil)
		}
	}
}

func (e *Engine) resolveRitual(r *ritual, players []*entity) error {
	switch r.spell.Effect {
	case "bond", "blood_inheritance":
		return e.settleGearCircle(r, players[0])
	case "summon_cow":
		owner := players[0]
		spec := cowAt(owner)
		if !e.canSummon(owner, spec) {
			return ErrActionDenied
		}
		_, err := e.spawnSummon(owner, spec)
		return err
	case "hunt":
		return e.beginHunt(r.target, players)
	case "shadow_rift":
		return e.openRift(e.ground.objects[r.prism], players)
	}
	return ErrActionDenied
}
