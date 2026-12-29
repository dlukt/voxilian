package sim

import (
	"bytes"
	"github.com/dlukt/voxilian/internal/world"
	"slices"
)

// AbilityRef keeps the stable spell and skill namespaces separate.
type AbilityRef struct {
	ID    uint16 `json:"id"`
	Spell bool   `json:"spell"`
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
	ForgetSchool func(proto int32) (int, bool)
	Atrophy      bool
	Available    func(school, level int) int
	Changed      func(PlayerView)
	Practiced    func(EntityID, WeaponPractice)
	Lookup       AbilityLookup
	NowMS        func() int64
	Submit       func(PlayerChange) bool
	Hard         func(world.Vec3) bool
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
	landed      bool // Weapon swings count on a miss, but only hits can improve.
	targetLevel int
}

func (e *Engine) submitGain(ent *entity, after PlayerView) error {
	c, err := ent.holdChange(after, ent.stomachAnchorTick, nil)
	if err != nil {
		return err
	}
	ent.change.automatic = true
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

func sameAbilities(a, b []PlayerAbilityState) bool {
	return slices.EqualFunc(a, b, func(x, y PlayerAbilityState) bool { return x.ID == y.ID && x.Ability == y.Ability })
}

// Compute which schools were used before resetting a single marker.
// This keeps losses independent of the order of the stored abilities.
func (e *Engine) expireWindow(a *Advancement, now int64, d *PlayerDurableState, intellect int) bool {
	points := a.Points
	if !a.Expire(now) {
		return false
	}
	high := points + (50-min(50, max(1, intellect)))*points/20
	for index, list := range [][]PlayerAbilityState{d.Spells, d.Skills} {
		used := make(map[int]bool)
		school := func(i int) (int, bool) {
			spec, ok := e.progression.Lookup(AbilityRef{uint16(list[i].ID), index == 0})
			return spec.School, ok && !spec.Excluded
		}
		if e.progression.Atrophy && points > 0 {
			for i, entry := range list {
				if !entry.AtrophyFlag {
					if key, ok := school(i); ok {
						used[key] = true
					}
				}
			}
			for i, entry := range list {
				if !entry.AtrophyFlag || entry.Ability <= 2 {
					continue
				}
				key, ok := school(i)
				if !ok {
					continue
				}
				roll, _ := rollBounded(e.rng, 1, 200)
				if roll < high {
					list[i].Ability--
					if !used[key] {
						list[i].Ability--
					}
				}
			}
		}
		for i := range list {
			list[i].AtrophyFlag = true
		}
	}
	return true
}

func (e *Engine) stepAdvancement(p *entity, tick uint32) {
	if !e.progression.enabled() || p.durable == nil || p.changeError() != nil || p.lifeState != PlayerLifeAlive || p.portalInFlight ||
		tick%uint32(e.tickHz) != 0 || !bytes.Contains(p.durable.Advancement, []byte(advTimerDueKey)) {
		return
	}
	now := e.progression.NowMS()
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil || a.DueMS == 0 || a.DueMS > now {
		return
	}
	after := p.view()
	e.expireWindow(&a, now, &after.Durable, p.combat.Intellect)
	after.Durable.Advancement, err = a.Encode()
	if err == nil {
		_ = e.submitGain(p, after)
	}
}

// train runs once after a resolved action. Counter-only changes use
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
	expired := e.expireWindow(&a, now, &view.Durable, p.combat.Intellect)
	bonus := 0
	if use.proficiency != 0 {
		use.ref.ID, bonus, err = a.Swing(e.rng, use.ref.ID, use.proficiency, use.landed)
		if err != nil {
			return
		}
	}
	awarded := false
	if use.ref.ID != 0 && !p.forgotten(use.ref) {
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
	if awarded || expired {
		// Defer the visible counter reset along with the award.
		if err := e.submitGain(p, view); err == nil && use.proficiency != 0 {
			p.change.practice = a.WeaponPractice()
		}
		return
	}
	p.durable = &view.Durable
	if use.proficiency != 0 && cfg.Practiced != nil {
		cfg.Practiced(p.id, a.WeaponPractice())
	}
}
