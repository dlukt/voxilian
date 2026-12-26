package sim

import "github.com/dlukt/voxilian/internal/world"

// KillCredit contains owner facts sampled at defeat. The trigger is a
// confirmed kill. A miss, failed write or stale completion cannot grant HP.
type KillCredit struct {
	trial                                                           trialProgress
	KarmaAct                                                        int
	Level                                                           int
	Monster, DidDamage, TookDamage, KillingBlow, Dodged, Ineligible bool
}
type HealthGain struct {
	Vitals               PlayerVitals
	GainChance, Highmark int
	Gained               bool
}

func PlanHPGain(rng RNG, v PlayerVitals, stamina, chance int, k KillCredit) (HealthGain, error) {
	result := HealthGain{Vitals: v, GainChance: chance}
	if err := v.Validate(); err != nil {
		return result, err
	}
	if stamina < 1 || stamina > 70 || k.Level < 1 {
		return result, ErrInvalidAdvancement
	}
	if !k.DidDamage || k.Ineligible {
		return result, nil
	}
	base := v.BaseMaxHP
	gain := 0
	roll := k.Level > base
	if roll {
		gain = 2
		if k.KillingBlow && k.TookDamage {
			gain++
		}
	} else if k.Level > base-5 && k.Monster && k.KillingBlow && k.TookDamage {
		gain = 1
	}
	if base < 30 {
		gain++
	}
	if v.MaxHP > 2*base && k.Level < v.MaxHP {
		gain /= 2
		roll = false
	}
	sum, ok := checkedAdd(int64(chance), int64(gain))
	if !ok {
		return result, ErrInvalidAdvancement
	}
	result.GainChance = int(sum)
	if !roll || base >= min(100+stamina, 150) {
		return result, nil
	}
	index := base * (100 - stamina) / 100
	result.Highmark = index * (index + 1)
	draw, err := rollBounded(rng, 1, result.Highmark)
	if err != nil {
		return result, err
	}
	if draw-min(10, (k.Level-base)/5) >= result.GainChance {
		return result, nil
	}
	next, delta, err := AdjustBaseMaxHP(v, 1, stamina)
	if err != nil {
		return result, err
	}
	next, _, err = AdjustMaxHP(next, delta)
	if err != nil {
		return result, err
	}
	next.HP = next.MaxHP
	next, err = ApplyExertion(next, -200*ExertionPerVigor, false)
	if err != nil {
		return result, err
	}
	result.Vitals, result.Gained = next, true
	result.GainChance = -(next.BaseMaxHP / 2)
	if next.BaseMaxHP > 30 {
		result.GainChance -= (50 - stamina) / 2
	}
	return result, nil
}

const (
	dealtDamage  int32 = 0x10
	tookDamage   int32 = 0x20
	evadedAttack int32 = 0x40
)

type creditRecipient struct {
	id     EntityID
	credit KillCredit
}

// Only the current opponent can supply the damage and defense flags.
func (p *entity) recordFight(enemy EntityID, flag int32) {
	if p.killTarget != enemy {
		if p.killTarget != 0 && flag != dealtDamage {
			return
		}
		p.killTarget = enemy
		p.durable.Flags &^= deathGainFlagResetMask
	}
	p.durable.Flags |= flag
}

func (e *Engine) recordDefeat(victim *entity, killer EntityID, level int, monster, excluded bool) {
	if !excluded {
		e.captureDeathLink(victim)
	}
	if !e.progression.enabled() || excluded || e.collision.VolumeFlagsAt(victim.position)&(world.SafeDeath|world.Arena) != 0 {
		return
	}
	for _, p := range e.nearby(victim.position, 96) {
		if p == victim || !p.isPlayer || p.killTarget != victim.id || p.lifeState != PlayerLifeAlive || p.durable == nil ||
			e.collision.VolumeFlagsAt(p.position)&(world.SafeDeath|world.Arena) != 0 {
			continue
		}
		f := p.durable.Flags
		if f&dealtDamage == 0 {
			continue
		}
		k := KillCredit{Level: level, Monster: monster, DidDamage: true, TookDamage: f&tookDamage != 0, KillingBlow: killer == p.id, Dodged: f&evadedAttack != 0}
		if k.KillingBlow && monster && victim.mob != nil && victim.mob.summon == nil {
			k.trial = e.captureTrial(p, victim.mob.slot.profile.ID)
		}
		if k.KillingBlow && (e.collision.VolumeFlagsAt(p.position)|e.collision.VolumeFlagsAt(victim.position))&world.NewbieArea == 0 {
			k.KarmaAct = -victim.karma()
		}
		victim.contributors = append(victim.contributors, creditRecipient{p.id, k})
		p.killTarget = 0
	}
}

func (e *Engine) confirmDefeat(victim *entity) {
	e.grantDeathLink(victim)
	e.confirmHaunt(victim)
	recipients := victim.contributors
	victim.contributors = nil
	victim.killTarget = 0
	for _, r := range recipients {
		p, err := e.registry.lookup(r.id)
		if err != nil || p.lifeState != PlayerLifeAlive || p.recoveryRequired {
			continue
		}
		p.killCredits = append(p.killCredits, r.credit)
		e.applyCredits(p)
	}
}

func (e *Engine) defensePractice(p *entity, level int) {
	gear, err := e.loadout(p)
	if err != nil {
		return
	}
	id := uint16(401)
	if gear.armed && !gear.weapon.Ranged && p.skill(402) > 0 {
		if roll, _ := RollD100(e.rng); roll < 30 {
			id = 402
		}
	}
	if id == 401 && gear.shield && p.skill(404) > 0 {
		if roll, _ := RollD100(e.rng); roll < 30 {
			id = 404
		}
	}
	e.train(p, practiceUse{ref: AbilityRef{ID: id}, targetLevel: level})
}

// If a previous award is in flight, keep subsequent credits on this
// generation only. Process them in defeat order after completion.
func (e *Engine) applyCredits(p *entity) {
	e.applyLinkGains(p)
	p.applyHauntMark()
	for len(p.killCredits) > 0 && p.change == nil && !p.recoveryRequired && !p.portalInFlight && p.lifeState == PlayerLifeAlive {
		k := p.killCredits[0]
		p.killCredits = p.killCredits[1:]
		state, err := DecodeAdvancement(p.durable.Advancement)
		if err != nil {
			continue
		}
		out, err := PlanHPGain(e.rng, p.vitals, p.runtimeInputs.EffectiveStamina, state.GainChance, k)
		if err != nil {
			continue
		}
		credited := false
		if k.trial.Step != 0 {
			credited = state.creditTrial(k.trial, e.progression.NowMS())
		}
		state.GainChance = out.GainChance
		karma := p.durable.Karma
		delta := k.alignmentChange(karma)
		if delta != 0 {
			karma = state.addKarma(karma, delta)
		}
		data, err := state.Encode()
		if err != nil {
			continue
		}
		if credited || out.Gained || delta != 0 {
			v := p.view()
			v.Durable.Karma, v.Durable.Advancement = karma, data
			v.Status.Vitals = out.Vitals
			if err := e.submitGain(p, v); err == nil {
				p.change.trialCredited = credited
				if !out.Gained && k.Dodged {
					p.change.defenseLevel = k.Level
				}
			}
		} else {
			p.durable.Advancement = data
			if k.Dodged {
				e.defensePractice(p, k.Level)
			}
		}
	}
}
