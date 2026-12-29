package sim

import (
	"context"
	"errors"
	"fmt"

	"github.com/dlukt/voxilian/internal/world"
)

// DeathRuntime is bound before the engine runs. Reserve may acquire
// queue capacity, but must never wait for I/O or for a worker.
type DeathRuntime struct {
	Penalties        DeathPenaltyWorkProvider
	ReservePortal    func() (PortalOfLifeWorkReservation, error)
	Cost             int
	NowSeconds       func() int64
	Reserve          func() (ImmediateDeathWorkReservation, error)
	Home, Underworld world.Vec3
	KeepItem         func(protoID int32) bool
}

type DamageResult struct {
	Applied int
	Killed  bool
	Token   DeathAttemptToken
}
type AttackResult struct {
	SwingResult
	DamageResult
}

func (e *Engine) lethalInput(b *entity, killer DeathKillerIdentity) ImmediateDeathResolvedInput {
	r := e.deathRuntime
	f := e.collision.VolumeFlagsAt(b.position)
	in := ImmediateDeathResolvedInput{
		NowSeconds: r.NowSeconds(), DefaultDeathCost: r.Cost, Killer: killer,
		Context:     DeathContext{NewbieZoneDeath: f&world.NewbieArea != 0, ArenaNonRealDeath: f&world.Arena != 0, SafePlayerAttack: f&world.SafeDeath != 0},
		StillNewbie: b.durable.Flags&deathPenaltyFlagTutorial == 0, Murderer: b.durable.Flags&FlagMurderer != 0,
		NewbieHomePlacement: r.Home, UnderworldPlacement: r.Underworld, RuntimeInputs: b.runtimeInputs,
	}
	for _, i := range b.durable.Items {
		keep := e.keepOnDeath(i)
		in.Items = append(in.Items, ImmediateDeathItemPolicy{ItemID: i.ID, DropOnDeath: !keep, RoomAccepts: true})
	}
	return in
}

func (e *Engine) lethal(b *entity, killer DeathKillerIdentity) (DamageResult, error) {
	r := e.deathRuntime
	if r.Reserve == nil || r.NowSeconds == nil {
		return DamageResult{}, ErrPlayerBusy
	}
	res, err := r.Reserve()
	if err != nil || res == nil {
		return DamageResult{}, fmt.Errorf("sim: reserve death: %w", errors.Join(ErrPlayerBusy, err))
	}
	in := e.lethalInput(b, killer)
	before, stamp := b.vitals, b.lastDeathSeconds
	// The pre-existing orchestration requires HP=0. Stage it privately
	// until the death lock and prepared queue job have both been accepted.
	b.vitals.HP = 0
	result, err := e.PlayerOrchestrateImmediateDeath(b.id, res, in)
	if err != nil || result.Disposition == ImmediateDeathBlocked {
		b.vitals, b.lastDeathSeconds = before, stamp
		if err == nil {
			err = ErrActionDenied
		}
		return DamageResult{}, err
	}
	e.breakTrance(b)
	if result.Disposition == ImmediateDeathAvoided {
		return DamageResult{Applied: before.HP - b.vitals.HP}, nil
	}
	if e.vitalsObs != nil {
		e.vitalsObs.OnPlayerVitalsChange(PlayerVitalsEvent{EntityID: b.id, Before: before, After: b.vitals})
	}
	return DamageResult{Applied: before.HP, Killed: true, Token: result.Token}, nil
}

// damagePlayer receives final capped damage, never a client amount.
// Keep ordinary hits and lethal handoff on the same owner.
func (e *Engine) damagePlayer(a, b *entity, damage int, spell uint16, unlawful bool) (DamageResult, error) {
	var result DamageResult
	if damage < 0 || b.vitals.HP <= 0 || b.lifeState != PlayerLifeAlive || b.changeError() != nil {
		return result, ErrActionDenied
	}
	var err error
	if damage >= b.vitals.HP {
		killer := DeathKillerIdentity{Kind: DeathKillerCharacter, CharacterID: a.characterID}
		if a.mob != nil {
			killer = DeathKillerIdentity{Kind: DeathKillerMob, MobID: int32(a.mob.slot.profile.ID)}
		}
		result, err = e.lethal(b, killer)
		if err != nil {
			return result, err
		}
	} else {
		_, loss, err := e.PlayerLoseHealth(b.id, damage, false)
		if err != nil {
			return result, err
		}
		result.Applied = loss.Applied
	}
	effect := EffectHit
	if result.Killed {
		effect = EffectLethal
		if unlawful && a.isPlayer {
			a.durable.Flags |= FlagMurderer
			e.rollHaunt(a, b)
		}
	}
	if result.Applied > 0 {
		if a.isPlayer {
			a.recordFight(b.id, dealtDamage)
		}
		if !result.Killed {
			b.recordFight(a.id, tookDamage)
		}
	}
	if result.Killed {
		e.recordDefeat(b, a.id, b.vitals.BaseMaxHP, false, false)
	}
	e.combatEffect(effect, a.id, b, spell, result.Applied)
	return result, nil
}

func (e *Engine) PlayerAttack(source, target EntityID) (AttackResult, error) {
	swing, err := e.prepareSwing(source, target)
	if err != nil {
		return AttackResult{}, err
	}
	if swing.Pending {
		return AttackResult{SwingResult: swing}, nil
	}
	return e.applySwing(source, target, swing)
}

func (e *Engine) applySwing(source, target EntityID, swing SwingResult) (AttackResult, error) {
	a, err := e.combatPlayer(source)
	if err != nil {
		return AttackResult{}, err
	}
	b, err := e.combatTarget(target)
	if err != nil {
		return AttackResult{}, err
	}
	out := AttackResult{SwingResult: swing}
	// Capture the target before a lethal hit can remove it. Only a
	// resolved attack counts, even when the hit roll already succeeded.
	practice := swing.Proficiency != 0 && !b.bramble()
	use := practiceUse{ref: AbilityRef{ID: swing.Stroke}, proficiency: swing.Proficiency, landed: swing.Hit.Landed}
	if b.mob != nil {
		use.targetLevel = b.mob.slot.profile.Level
	}
	out.DamageResult, err = e.routeDamage(a, b, damageIntent{amount: swing.Damage, miss: !swing.Hit.Landed, unlawful: swing.Unlawful})
	if err != nil {
		return out, err
	}
	e.inheritedHit(a, b, out)
	if out.Applied > 0 && !out.Killed {
		if form := a.morph(e.gameTick()); form != nil && swing.Stroke == 0 {
			e.expose(a, b, form.Exposures)
		} else {
			e.disarm(a, b)
		}
	}
	if practice {
		e.train(a, use)
	}
	return out, nil
}

type attackRequest struct{ source, target EntityID }

func (r attackRequest) apply(e *Engine) (AttackResult, error) {
	return e.PlayerAttack(r.source, r.target)
}
func (e *Engine) EnqueuePlayerAttack(ctx context.Context, source, target EntityID) (AttackResult, error) {
	return submitOwner(ctx, e, attackRequest{source, target})
}
