package sim

import "github.com/dlukt/voxilian/internal/world"

const revenantPursuit = "revenant"
const revenantProto = 1050

type haunting struct {
	epoch, next uint64
	live        EntityID
	kills       int
	pending     int8
}
type hauntRecipient struct {
	killer EntityID
	life   uint64
}

func (p *entity) currentHaunt() *haunting {
	if p.haunt.epoch != p.deathEpoch {
		p.haunt = haunting{epoch: p.deathEpoch}
	}
	return &p.haunt
}

// Capture the field and the killer's remaining health at the blow.
// Until the victim's receipt arrives, the roll has no world effect.
func (e *Engine) rollHaunt(killer, victim *entity) {
	if killer == victim || victim.durable.Flags&(FlagOutlaw|FlagMurderer) != 0 {
		return
	}
	victim.murderedBy = killer.characterID
	h := killer.currentHaunt()
	h.kills = min(20, h.kills+1)
	hp := killer.vitals.BaseMaxHP
	delta := killer.karma() - victim.karma()
	if delta < 0 {
		delta = -delta
	}
	chance := 10 + 10*hp/victim.vitals.BaseMaxHP + delta/20 + min(20, 20*killer.vitals.HP/hp)
	chance = min(30, max(2, chance)) + 5*h.kills
	if f := e.roomAt(killer, "martyrs_battleground"); f != nil {
		chance += chance * (50 + f.power) / 100
	}
	if roll, _ := RollD100(e.rng); roll < chance {
		victim.hauntOnDeath = hauntRecipient{killer.id, killer.deathEpoch}
	}
}

func (e *Engine) confirmHaunt(victim *entity) {
	if victim.murderedBy != 0 {
		e.lastMurderer = victim.murderedBy
		victim.murderedBy = 0
	}
	r := victim.hauntOnDeath
	victim.hauntOnDeath = hauntRecipient{}
	if r.killer == 0 {
		return
	}
	p, err := e.registry.lookup(r.killer)
	if err != nil || p.lifeState != PlayerLifeAlive || p.recoveryRequired || p.deathEpoch != r.life {
		return
	}
	p.currentHaunt().pending = 1
	p.applyHauntMark()
}

func (p *entity) applyHauntMark() {
	if p.haunt.pending == 0 || p.changeError() != nil || p.lifeState != PlayerLifeAlive {
		return
	}
	if p.currentHaunt().pending > 0 {
		p.durable.Flags |= deathPenaltyFlagHaunted
	} else if p.haunt.pending < 0 {
		p.durable.Flags &^= deathPenaltyFlagHaunted
	}
	p.haunt.pending = 0
}

func (e *Engine) hauntAllowed(p *entity) bool {
	return e.collision.VolumeFlagsAt(p.position)&(world.NoCombat|world.NoMobCombat|world.SafeDeath|world.Underworld|world.Arena) == 0
}
func (e *Engine) stepHaunt(p *entity) {
	h := p.currentHaunt()
	p.applyHauntMark()
	if p.durable.Flags&deathPenaltyFlagHaunted == 0 || h.live != 0 || h.next > e.elapsedTicks {
		return
	}
	h.next = e.elapsedTicks + uint64(e.tickHz)
	if !e.hauntAllowed(p) || p.pendingDeath != nil {
		return
	}
	hp := p.vitals.BaseMaxHP
	level, diff := hp*110/100+7*h.kills, min(9, max(4, hp/12))
	if h.kills == 0 {
		level, diff = hp*150/100, min(10, max(4, hp/10))
	}
	m, err := e.spawnSummon(p, summonSpec{kind: revenantPursuit, proto: revenantProto, target: p.id, position: p.position, level: level, difficulty: diff, karma: -p.karma()})
	if err == nil {
		h.live = m.id
	}
}
