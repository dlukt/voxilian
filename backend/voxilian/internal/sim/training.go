package sim

import "github.com/dlukt/voxilian/internal/world"

// AbilityRef keeps the stable spell and skill namespaces separate.
type AbilityRef struct {
	ID    uint16
	Spell bool
}

type AbilityProfile struct {
	School, Level, Chance, MinHP int
	Requisite                    string
	Excluded                     bool
}
type AbilityLookup func(AbilityRef) (AbilityProfile, bool)

// Progression is immutable during Run. Submit is a nonblocking transfer
// of one held proposal. False means it never entered a worker.
type Progression struct {
	Available func(school, level int) int
	Changed   func(PlayerView)
	Lookup    AbilityLookup
	NowMS     func() int64
	Submit    func(PlayerChange) bool
	Hard      func(world.Vec3) bool
}

func (p Progression) enabled() bool { return p.Lookup != nil && p.NowMS != nil && p.Submit != nil }

func (p *entity) requisite(name string) int {
	switch name {
	case "might":
		return p.combat.Might
	case "intellect":
		return p.combat.Intellect
	case "stamina":
		return p.runtimeInputs.EffectiveStamina
	case "agility":
		return p.combat.Agility
	case "mysticism":
		return p.runtimeInputs.EffectiveMysticism
	case "aim":
		return p.combat.Aim
	}
	return 0
}

type schoolLevels [8]int

func schoolCost(level int) int { return [...]int{0, 1, 2, 4, 6, 8, 10}[level] }
func (s schoolLevels) points(except int) int {
	n := 0
	for i, v := range s {
		if i != except {
			n += schoolCost(v)
		}
	}
	return n
}

// Reject unknown abilities to avoid underestimating the student's load.
func (resolve AbilityLookup) levels(d PlayerDurableState) (schoolLevels, bool) {
	var out schoolLevels
	for kind, list := range [][]PlayerAbilityState{d.Skills, d.Spells} {
		for _, row := range list {
			spec, ok := resolve(AbilityRef{uint16(row.ID), kind == 1})
			if !ok {
				return out, false
			}
			if spec.Excluded {
				continue
			}
			if spec.Level < 1 || spec.Level > 6 || spec.School < 1 || spec.School > 7 {
				return out, false
			}
			out[spec.School] = max(out[spec.School], spec.Level)
		}
	}
	return out, true
}

type practiceUse struct {
	ref         AbilityRef
	proficiency uint16
	targetLevel int
}

func (e *Engine) submitGain(ent *entity, after PlayerView) error {
	c, err := ent.holdChange(after, ent.stomachAnchorTick, nil)
	if err != nil {
		return err
	}
	if !e.progression.Submit(c) {
		// At most one proposal per resident. No unbounded goroutine or
		// second roll while the store's permits are all in use.
		if e.deferredGains == nil {
			e.deferredGains = make(map[EntityID]PlayerChange)
		}
		e.deferredGains[ent.id] = c
	}
	return nil
}
func (e *Engine) retryGain(ent *entity) {
	if c, ok := e.deferredGains[ent.id]; ok {
		if ent.change == nil || ent.change.token != c.Token || e.progression.Submit(c) {
			delete(e.deferredGains, ent.id)
		}
	}
}

func (a *Advancement) expireWindow(now int64, d *PlayerDurableState) {
	if !a.Expire(now) {
		return
	}
	for _, list := range [][]PlayerAbilityState{d.Spells, d.Skills} {
		for i := range list {
			list[i].AtrophyFlag = true
		}
	}
}

// train runs once after a successful action. Counter-only changes use
// ordinary persistence. A milestone must stay private until its CAS.
func (e *Engine) train(p *entity, use practiceUse) {
	cfg := e.progression
	if !cfg.enabled() || p.durable == nil || p.lifeState != PlayerLifeAlive || p.changeError() != nil || p.portalInFlight ||
		e.collision.VolumeFlagsAt(p.position)&(world.SafeDeath|world.Arena) != 0 {
		return
	}
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil {
		return
	}
	view := p.view()
	now := cfg.NowMS()
	a.expireWindow(now, &view.Durable)
	bonus := 0
	if use.proficiency != 0 {
		use.ref.ID, bonus, err = a.Swing(e.rng, use.ref.ID, use.proficiency)
		if err != nil {
			return
		}
	}
	awarded := false
	if use.ref.ID != 0 {
		rows := view.Durable.Skills
		if use.ref.Spell {
			rows = view.Durable.Spells
		}
		for i, row := range rows {
			if row.ID != int32(use.ref.ID) {
				continue
			}
			profile, ok := cfg.Lookup(use.ref)
			if !ok || profile.Level > 6 || profile.Chance == 0 {
				break
			}
			levels, ok := cfg.Lookup.levels(view.Durable)
			if !ok {
				return
			}
			hard := cfg.Hard != nil && cfg.Hard(p.position)
			next, err := a.Practice(e.rng, now, profile.School, Improvement{
				Spell: use.ref.Spell, Ability: int(row.Ability), Requisite: p.requisite(profile.Requisite),
				Intellect: p.combat.Intellect, Level: profile.Level, Base: profile.Chance, Rate: 100,
				Others: levels.points(profile.School), TargetLevel: use.targetLevel, SwingBonus: bonus, Hard: hard,
			})
			if err != nil {
				return
			}
			rows[i].AtrophyFlag = false
			rows[i].Ability = int16(next)
			awarded = next > int(row.Ability)
			break
		}
	}
	view.Durable.Advancement, err = a.Encode()
	if err != nil {
		return
	}
	if awarded {
		_ = e.submitGain(p, view)
		return
	}
	p.durable = &view.Durable
}
