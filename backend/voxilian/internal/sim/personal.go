package sim

import (
	"context"
	"errors"
)

// ownerRequest is deliberately private. Only typed sim commands can
// implement it. Callers can't run arbitrary closures on the owner.
type ownerRequest[T any] interface {
	apply(*Engine) (T, error)
}

type ownerResult[T any] struct {
	value T
	err   error
}
type ownerCommand[T any] struct {
	request ownerRequest[T]
	result  chan ownerResult[T]
}

func (c ownerCommand[T]) execute(e *Engine) {
	value, err := c.request.apply(e)
	c.result <- ownerResult[T]{value, err}
}
func (c ownerCommand[T]) fail(err error) { c.result <- ownerResult[T]{err: err} }

// submitOwner retains §5.2.10's definitive result after admission,
// including when the caller's context expires before execution.
func submitOwner[T any](ctx context.Context, e *Engine, r ownerRequest[T]) (T, error) {
	cmd := ownerCommand[T]{request: r, result: make(chan ownerResult[T], 1)}
	if err := e.admit(ctx, cmd); err != nil {
		var zero T
		return zero, err
	}
	res := <-cmd.result
	return res.value, res.err
}

// ErrActionDenied means the request was well formed but gameplay rules
// disallow it. It is distinct from a session lifecycle error.
var ErrActionDenied = errors.New("sim: action denied")

const FlagSafetyOff int32 = 1

type PersonalActionKind uint8

const (
	StartRest PersonalActionKind = iota + 1
	StopRest
	ToggleSafety
	UseSkill
)

type PersonalAction struct {
	Kind    PersonalActionKind
	SkillID uint16
}

// PlayerStatus is the owner's private HUD value, with no mutable aliases.
type PlayerStatus struct {
	morphHP       int
	healthDebt    int
	Perception    Perception
	RestReduction int
	Vitals        PlayerVitals
	Resting       bool
	Safety        bool
}

// RestLimit is a HUD and recovery limit. The durable threshold
// is never overwritten by temporary spell effects.
func (s PlayerStatus) RestLimit() int {
	return max(minRestThreshold, s.Vitals.RestThreshold-s.RestReduction)
}

func (ent *entity) restReduction() int {
	if mark := ent.conditions["mark_of_dishonor"]; mark != nil {
		return mark.amount
	}
	return 0
}

func (ent *entity) restVitals() PlayerVitals {
	v := ent.vitals
	v.RestThreshold = ent.status().RestLimit()
	return v
}

func (ent *entity) status() PlayerStatus {
	debt := 0
	if c := ent.conditions["denial"]; c != nil {
		debt = c.amount
	}
	delta := 0
	if c := ent.conditions["morph"]; c != nil {
		delta = c.amount
	}
	return PlayerStatus{morphHP: delta, healthDebt: debt, Perception: ent.perception, Vitals: ent.vitals, RestReduction: ent.restReduction(), Resting: ent.restArmed, Safety: ent.durable == nil || ent.durable.Flags&FlagSafetyOff == 0}
}

// PlayerPersonalAction is owner-local. Item use requires separate
// persistence coordination and cannot bypass that path via a skill ID.
func (e *Engine) PlayerPersonalAction(id EntityID, action PersonalAction) (PlayerStatus, error) {
	ent, err := e.resolveActivePlayer(id)
	if err != nil {
		return PlayerStatus{}, err
	}
	switch action.Kind {
	case StartRest:
		err = e.PlayerStartResting(id)
	case StopRest:
		err = e.PlayerStopResting(id)
	case UseSkill:
		if action.SkillID != SecondWindSkill {
			return PlayerStatus{}, ErrActionDenied
		}
		after, ok, boostErr := ent.windBoost(ent.vitals)
		if boostErr != nil {
			return PlayerStatus{}, boostErr
		}
		if !ok {
			return PlayerStatus{}, ErrActionDenied
		}
		err = e.commitVitals(ent, after)
	case ToggleSafety:
		if ent.durable == nil {
			return PlayerStatus{}, ErrActionDenied
		}
		ent.durable.Flags ^= FlagSafetyOff
	default:
		return PlayerStatus{}, ErrActionDenied
	}
	if err != nil {
		return PlayerStatus{}, err
	}
	ent.actedSinceEntry = true
	if action.Kind == UseSkill {
		e.train(ent, practiceUse{ref: AbilityRef{ID: action.SkillID}})
	}
	return ent.status(), nil
}

type personalRequest struct {
	id     EntityID
	action PersonalAction
}

func (r personalRequest) apply(e *Engine) (PlayerStatus, error) {
	return e.PlayerPersonalAction(r.id, r.action)
}
func (e *Engine) EnqueuePersonalAction(ctx context.Context, id EntityID, action PersonalAction) (PlayerStatus, error) {
	return submitOwner(ctx, e, personalRequest{id, action})
}

// SecondWindSkill is a stable catalog ID, not a local entity handle.
const SecondWindSkill uint16 = 405

func abilityOf(list []PlayerAbilityState, id uint16) int {
	for _, a := range list {
		if a.ID == int32(id) {
			return int(a.Ability)
		}
	}
	return 0
}

func (ent *entity) skill(id uint16) int {
	if ent.durable == nil || ent.forgotten(AbilityRef{ID: id}) {
		return 0
	}
	return abilityOf(ent.durable.Skills, id)
}

// windBoost composes on the post-spend value, so a failed preflight
// can't publish a partial charge, threshold change or HUD event.
func (ent *entity) windBoost(v PlayerVitals) (PlayerVitals, bool, error) {
	if v.Vigor >= 25 || v.WindSeconds != 0 {
		return v, false, nil
	}
	ability := ent.skill(SecondWindSkill)
	if ability == 0 {
		return v, false, nil
	}
	stamina := ent.runtimeInputs.EffectiveStamina
	v.RestThreshold = 10
	after, err := ApplyExertion(v, -10000*int64(40+stamina/2+ability), false)
	if err != nil {
		return v, false, err
	}
	after.WindSeconds = 600 - 3*(stamina+(100-stamina)*ability/100)
	return after, true, nil
}

func (e *Engine) stepSecondWind(ent *entity) {
	if ent.vitals.WindSeconds == 0 {
		return
	}
	ent.windTicks++
	if ent.windTicks < e.tickHz {
		return
	}
	ent.windTicks = 0
	after := ent.vitals
	after.WindSeconds--
	if after.WindSeconds == 0 {
		after.RestThreshold = 80 + (ent.skill(SecondWindSkill)+1)/5
	}
	e.commitRuntimeVitals(ent, after, "second wind")
}

// Food is trusted prototype data. Only mana-only food (mint) can
// bypass the Second Wind restriction. Values are in whole points.
type Food struct {
	Nutrition int
	Filling   int
	Mana      int
}

// PlanFood stages vitals for an atomic inventory debit. Even the lazy
// decay remains uncommitted on refusal or failed persistence.
func PlanFood(before PlayerVitals, elapsedSeconds int64, food Food) (PlayerVitals, error) {
	if err := before.Validate(); err != nil {
		return before, err
	}
	if food.Nutrition < 0 || food.Nutrition > maxVigor || food.Mana < 0 || food.Mana > 65535 ||
		food.Filling < 0 || food.Filling > maxStomach || food.Mana == 0 && food.Nutrition == 0 ||
		before.WindSeconds > 0 && food.Nutrition != 0 {
		return before, ErrActionDenied
	}
	stomach, err := DecayStomach(before.Stomach, elapsedSeconds)
	if err != nil {
		return before, err
	}
	if ok, err := CanEat(stomach, food.Filling); err != nil || !ok {
		return before, ErrActionDenied
	}
	after := before
	after.Stomach = stomach + food.Filling
	if food.Nutrition > 0 {
		after, err = ApplyExertion(after, -10000*int64(food.Nutrition), false)
		if err != nil {
			return before, err
		}
	}
	if food.Mana > 0 {
		after, _, err = GainMana(after, food.Mana, true)
		if err != nil {
			return before, err
		}
	}
	return after, nil
}
