package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"math"
)

// CombatAttributes complements the effective Stamina and Mysticism
// already carried in PlayerVitalsRuntimeInputs.
type CombatAttributes struct{ Might, Intellect, Agility, Aim int }

func (a CombatAttributes) valid() bool {
	return min(a.Might, a.Intellect, a.Agility, a.Aim) >= 1 && max(a.Might, a.Intellect, a.Agility, a.Aim) <= 70
}

const (
	FlagMurderer        = deathPenaltyFlagMurderer
	FlagOutlaw          = deathPenaltyFlagOutlaw
	FlagPKEnabled int32 = 0x400
)

func PKEligible(baseMaxHP int, flags int32) bool {
	return baseMaxHP >= 30 || flags&(FlagMurderer|FlagOutlaw|FlagPKEnabled) != 0
}

type TargetCheck struct {
	Source, Target EntityID
	Reach          int
	Hostile, Magic bool
}
type TargetResolution struct {
	DistanceSquared      float64
	ClearSight, Unlawful bool
}

func distanceSquared(a, b world.Vec3) float64 {
	x, y, z := b.X-a.X, b.Y-a.Y, b.Z-a.Z
	return x*x + y*y + z*z
}

// Only call after the distance has been bounded by the action's reach.
func (e *Engine) clearSight(a, b world.Vec3, d2 float64) bool {
	steps := int(math.Ceil(math.Sqrt(d2) / MaxCollisionStepMeters))
	for n := 1; n <= steps; n++ {
		f := float64(n) / float64(steps)
		if e.collision.SolidAt(world.Vec3{X: a.X + f*(b.X-a.X), Y: a.Y + f*(b.Y-a.Y), Z: a.Z + f*(b.Z-a.Z)}) {
			return false
		}
	}
	return true
}

func (e *Engine) combatPlayer(id EntityID) (*entity, error) {
	ent, err := e.resolveActivePlayer(id)
	if err != nil {
		return nil, err
	}
	if ent.durable == nil || !ent.combat.valid() || ent.vitals.HP <= 0 {
		return nil, ErrActionDenied
	}
	return ent, nil
}

// CheckPlayerTarget is an owner-only, read-only query. Never use a
// previous tick's check to authorize a later action.
func (e *Engine) CheckPlayerTarget(req TargetCheck) (TargetResolution, error) {
	a, err := e.combatPlayer(req.Source)
	if err != nil {
		return TargetResolution{}, err
	}
	b, err := e.combatPlayer(req.Target)
	if err != nil {
		return TargetResolution{}, err
	}
	return e.checkTarget(a, b, req)
}

func (e *Engine) checkTarget(a, b *entity, req TargetCheck) (TargetResolution, error) {
	var out TargetResolution
	if req.Reach < 0 || req.Reach > 96 || (req.Hostile && a == b) {
		return out, ErrActionDenied
	}
	d2 := distanceSquared(a.position, b.position)
	if d2 > float64(req.Reach*req.Reach) {
		return out, ErrActionDenied
	}
	f, g := e.collision.VolumeFlagsAt(a.position), e.collision.VolumeFlagsAt(b.position)
	if req.Magic && (f|g)&world.NoMagic != 0 {
		return out, ErrActionDenied
	}
	if req.Hostile {
		if (f|g)&(world.NoCombat|world.NoPK) != 0 {
			return out, ErrActionDenied
		}
		if f&g&(world.Arena|world.KillZone) == 0 {
			if !PKEligible(a.vitals.BaseMaxHP, a.durable.Flags) || !PKEligible(b.vitals.BaseMaxHP, b.durable.Flags) {
				return out, ErrActionDenied
			}
			lawful := b.durable.Flags&(FlagMurderer|FlagOutlaw) == 0
			if lawful && a.durable.Flags&FlagSafetyOff == 0 {
				return out, ErrActionDenied
			}
			out.Unlawful = lawful
		}
	}
	clear := e.clearSight(a.position, b.position, d2)
	if !clear && !req.Magic {
		return TargetResolution{}, ErrActionDenied
	}
	out.ClearSight = clear
	out.DistanceSquared = d2
	return out, nil
}
