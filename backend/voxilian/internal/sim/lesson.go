package sim

import (
	"context"
	"errors"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

// LearnRequirement describes the top-three gate. Available zero is the
// level-one sentinel. Higher levels cannot be bought without a foundation.
type LearnRequirement struct {
	Have, Need int
	Allowed    bool
}

func LearnPoints(points, intellect, available int, previous []int) (LearnRequirement, error) {
	if points < 0 || points > 70 || intellect < 1 || intellect > 70 || available < len(previous) {
		return LearnRequirement{}, ErrInvalidAdvancement
	}
	var best [3]int
	for _, power := range previous {
		if power < 1 || power > 99 {
			return LearnRequirement{}, ErrInvalidAdvancement
		}
		for i, v := range best {
			if power > v {
				power, best[i] = v, power
			}
		}
	}
	have := best[0] + best[1] + best[2]
	need := max(75, 7*points+185-intellect*14/5)
	switch available {
	case 0:
		have = 297
	case 1, 2:
		need = need * available / 3
	}
	return LearnRequirement{have, need, have >= need}, nil
}

func (ref AbilityRef) Listing() uint16 {
	if ref.ID == 0 || ref.ID > 32767 {
		return 0
	}
	if ref.Spell {
		return ref.ID
	}
	return ref.ID | 0x8000
}
func (a Advancement) unlocked(key string) bool {
	return slices.Contains(a.unlocks, key)
}
func (a Advancement) meetsUnlock(ref AbilityRef, spec AbilityProfile) bool {
	switch {
	case spec.School == 1 && spec.Level >= 3:
		return a.unlocked("shalille_disciple")
	case spec.School == 2 && spec.Level >= 3:
		return a.unlocked("qor_disciple")
	case !ref.Spell && ref.ID == 453:
		return a.unlocked("scimitar")
	default:
		return true
	}
}

func (e *Engine) lessonRoster(roster []AbilityRef) (map[uint16]AbilityRef, error) {
	if e.progression.Lookup == nil || len(roster) == 0 || len(roster) > 1024 {
		return nil, ErrActionDenied
	}
	m := make(map[uint16]AbilityRef, len(roster))
	for _, ref := range roster {
		id := ref.Listing()
		a, ok := e.progression.Lookup(ref)
		if !ok || a.Excluded || id == 0 || m[id].ID != 0 || a.Requisite == "" {
			return nil, ErrActionDenied
		}
		m[id] = ref
	}
	return m, nil
}

type trainerRoster struct {
	proto   uint16
	lessons map[uint16]AbilityRef
}

// An NPC's roster is frozen when this resident is installed. Other
// shop roles cannot offer an implicit lesson by reusing a listing ID.
func (e *Engine) AddTrainer(proto uint16, pos world.Vec3, roster []AbilityRef) (EntitySnapshot, error) {
	if proto == 0 || world.ValidatePosition(pos) != nil || e.collision.SolidAt(pos) {
		return EntitySnapshot{}, ErrActionDenied
	}
	m, err := e.lessonRoster(roster)
	if err != nil {
		return EntitySnapshot{}, err
	}
	s, err := e.AddEntity(pos)
	if err != nil {
		return EntitySnapshot{}, err
	}
	npc, _ := e.registry.lookup(s.ID)
	npc.trainer = &trainerRoster{proto, m}
	if e.worldEvents != nil {
		e.worldEvents(WorldEvent{Entity: s.ID, Kind: KindNPC, Proto: proto, Position: pos, Tick: e.CurrentTick()})
	}
	return s, nil
}

// LessonShortfall lets an in-range student see the same point check
// used for admission without exposing unrelated character state.
type LessonShortfall struct {
	Tier, Have, Need int
	Spell            bool
}

func (*LessonShortfall) Error() string { return "sim: insufficient lesson points" }
func (*LessonShortfall) Unwrap() error { return ErrActionDenied }

func (c Progression) checkLesson(p *entity, ref AbilityRef, spec AbilityProfile) error {
	d := *p.durable
	levels, ok := c.Lookup.levels(d)
	if !ok || spec.School < 1 || spec.School > 7 || spec.Level < 1 || spec.Level > 6 || spec.Excluded || p.vitals.BaseMaxHP < spec.MinHP {
		return ErrActionDenied
	}
	// Swap needs a Riija spell above level 3 even for a Qor peer.
	if ref.Spell && ref.ID == 55 && levels[5] <= 3 {
		return ErrActionDenied
	}
	if spec.School == 1 || spec.School == 2 {
		eligible, err := KarmaEligible((SpellProfile{School: spec.School}).school(), spec.Level, int(d.Karma))
		if err != nil || !eligible || levels[3-spec.School] > 0 {
			return ErrActionDenied
		}
	}
	list := d.Skills
	if ref.Spell {
		list = d.Spells
	}
	var prev []int
	peers := 0
	for _, entry := range list {
		if entry.ID == int32(ref.ID) {
			return ErrActionDenied
		}
		other, ok := c.Lookup(AbilityRef{uint16(entry.ID), ref.Spell})
		if !ok {
			return ErrActionDenied
		}
		if other.Excluded || other.School != spec.School {
			continue
		}
		switch other.Level {
		case spec.Level:
			peers++
		case spec.Level - 1:
			prev = append(prev, int(entry.Ability))
		}
	}
	if levels[spec.School] > spec.Level || peers > 0 && (spec.Level >= 3 || peers >= 2) {
		return nil
	}
	available := 0
	if spec.Level > 1 {
		if c.Available == nil {
			return ErrActionDenied
		}
		available = c.Available(spec.School, spec.Level-1)
		if available == 0 {
			return ErrActionDenied
		}
	}
	levels[spec.School] = spec.Level
	gate, err := LearnPoints(levels.points(0), p.combat.Intellect, available, prev)
	if err != nil {
		return ErrActionDenied
	}
	if !gate.Allowed {
		if spec.Level == 1 {
			return ErrActionDenied
		}
		return &LessonShortfall{Tier: spec.Level - 1, Have: gate.Have, Need: gate.Need, Spell: ref.Spell}
	}
	return nil
}

var ErrNotTrainer = errors.New("sim: target has no lessons")

type Lesson struct {
	Student, Teacher  EntityID
	Listing, Quantity uint16
}

func (e *Engine) BeginLesson(in Lesson) (PlayerChange, error) {
	p, err := e.combatPlayer(in.Student)
	if err != nil {
		return PlayerChange{}, err
	}
	teacher, err := e.registry.lookup(in.Teacher)
	if err != nil {
		return PlayerChange{}, err
	}
	if teacher.trainer == nil {
		return PlayerChange{}, ErrNotTrainer
	}
	ref, ok := teacher.trainer.lessons[in.Listing]
	if !ok || in.Quantity != 1 || !e.serviceContact(p, teacher) {
		return PlayerChange{}, ErrActionDenied
	}
	cfg := e.progression
	if cfg.Lookup == nil || cfg.NowMS == nil {
		return PlayerChange{}, ErrActionDenied
	}
	spec, ok := cfg.Lookup(ref)
	req := p.requisite(spec.Requisite)
	if !ok || req < 1 {
		return PlayerChange{}, ErrActionDenied
	}
	if err := cfg.checkLesson(p, ref, spec); err != nil {
		return PlayerChange{}, err
	}
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil || !a.meetsUnlock(ref, spec) {
		return PlayerChange{}, ErrActionDenied
	}
	after := p.view()
	now := cfg.NowMS()
	e.expireWindow(&a, now, &after.Durable, p.combat.Intellect)
	cost := 4
	list := &after.Durable.Skills
	if ref.Spell {
		cost, list = 2, &after.Durable.Spells
	}
	if a.Points+cost > advancementLimit {
		return PlayerChange{}, ErrActionDenied
	}
	power, err := rollBounded(e.rng, req/2, req)
	if err != nil {
		return PlayerChange{}, err
	}
	if err = a.Charge(e.rng, now, cost); err != nil {
		return PlayerChange{}, err
	}
	after.Durable.Advancement, err = a.Encode()
	if err != nil {
		return PlayerChange{}, err
	}
	*list = append(*list, PlayerAbilityState{ID: int32(ref.ID), Ability: int16(min(25, max(1, power/2)))})
	return p.holdChange(after, p.stomachAnchorTick, nil)
}
func (in Lesson) apply(e *Engine) (PlayerChange, error) { return e.BeginLesson(in) }
func (e *Engine) EnqueueBeginLesson(ctx context.Context, in Lesson) (PlayerChange, error) {
	return submitOwner(ctx, e, in)
}
