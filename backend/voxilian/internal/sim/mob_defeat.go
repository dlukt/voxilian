package sim

import (
	"context"
	"encoding/json"
	"github.com/dlukt/voxilian/internal/world"
	"math"
	"slices"
)

// A successful reservation guarantees one nonblocking Submit. A full
// worker queue consumes neither the lethal HP nor a single loot roll.
type MobKillReserve func() (MobPermit, bool)
type MobPermit struct {
	Operation [16]byte
	Submit    func(MobDefeat)
}
type MobDefeatToken struct {
	Entity    EntityID
	Operation [16]byte
}
type MobDefeat struct {
	Token    MobDefeatToken
	Killer   CharacterID
	Mob      uint16
	At       int64
	Position world.Vec3
	Drops    []LootDrop
}
type pendingMobDefeat struct {
	request MobDefeat
	source  EntityID
	spell   uint16
	applied int
}

func (e *Engine) damageMob(a, b *entity, damage int, spell uint16) (DamageResult, error) {
	m := b.mob
	if !a.isPlayer || a.durable == nil || m == nil || !m.slot.profile.Hostile() || m.hp <= 0 || damage < 0 {
		return DamageResult{}, ErrActionDenied
	}
	result := DamageResult{Applied: min(damage, m.hp), Killed: damage >= m.hp}
	if result.Applied == 0 {
		return result, nil
	}
	var permit MobPermit
	if result.Killed && m.summon == nil {
		if e.mobKills == nil || e.deathRuntime.NowSeconds == nil {
			return DamageResult{}, ErrPlayerBusy
		}
		var ok bool
		permit, ok = e.mobKills()
		if !ok || permit.Operation == ([16]byte{}) || permit.Submit == nil {
			return DamageResult{}, ErrPlayerBusy
		}
	}
	e.breakTrance(b)
	if m.ai.activity == MobCasting {
		m.ai.activity = MobWaiting
	}
	m.hp -= result.Applied
	a.recordFight(b.id, dealtDamage)
	if !result.Killed {
		e.retaliate(b, a)
		e.combatEffect(EffectHit, a.id, b, spell, result.Applied)
		return result, nil
	}
	if m.summon != nil {
		e.combatEffect(EffectLethal, a.id, b, spell, result.Applied)
		if err := e.RemoveEntity(b.id); err != nil {
			return DamageResult{}, err
		}
		e.population.stats.Defeats++
		return result, nil
	}
	e.endAreas(b.id)
	// The profile and engine RNG were validated at installation.
	proto := m.slot.profile
	loot, _ := proto.loot(e.rng)
	req := MobDefeat{Token: MobDefeatToken{b.id, permit.Operation}, Killer: a.characterID, Mob: proto.ID, At: e.deathRuntime.NowSeconds(), Position: b.position, Drops: loot}
	m.defeat = &pendingMobDefeat{request: req, source: a.id, spell: spell, applied: result.Applied}
	m.ai.activity = MobDefeated
	m.ai.target = 0
	e.mobMove(b, e.CurrentTick(), mobDecision{})
	e.population.stats.Pending++
	e.recordDefeat(b, a.id, proto.Level, true, proto.Flags&(MobNoAdvancement|MobIllusion) != 0)
	req.Drops = slices.Clone(loot)
	permit.Submit(req)
	return result, nil
}

func (r MobDefeat) matches(objects []GroundObject) bool {
	if len(objects) != 1+len(r.Drops) {
		return false
	}
	n := 0
	corpse := false
	for _, o := range objects {
		if !o.valid() || o.Revision != 0 || o.Victim != 0 || o.ProtectedUntil != 0 || !sameDropPosition(o.Position, r.Position) {
			return false
		}
		switch o.Kind {
		case KindMobCorpse:
			if corpse || o.Mob != r.Mob || o.ExpiresAt != r.At+180 {
				return false
			}
			corpse = true
		case KindGroundItem:
			if n >= len(r.Drops) {
				return false
			}
			item, d := o.Item, r.Drops[n]
			var mods bonuses
			if item.ProtoID != d.ProtoID || item.Hits != d.Hits || item.Qty != d.Qty || json.Unmarshal(item.Enchants, &mods) != nil || mods.Hit != int(d.Strength) || mods.Damage != int(d.Strength) {
				return false
			}
			n++
		default:
			return false
		}
	}
	return corpse && n == len(r.Drops)
}
func sameDropPosition(a, b world.Vec3) bool {
	return math.Round(a.X*1000) == math.Round(b.X*1000) && math.Round(a.Y*1000) == math.Round(b.Y*1000) && math.Round(a.Z*1000) == math.Round(b.Z*1000)
}

// FinishMobDefeat admits only the precise operation for this resident.
// Publish drops, retire identity, then release advancement as one turn.
func (e *Engine) FinishMobDefeat(t MobDefeatToken, objects []GroundObject) error {
	p, err := e.registry.lookup(t.Entity)
	if err != nil || p.mob == nil || p.mob.defeat == nil {
		return ErrActionDenied
	}
	d := p.mob.defeat
	if d.request.Token != t || !d.request.matches(objects) {
		return ErrActionDenied
	}
	for _, o := range objects {
		if _, ok := e.ground.byKey[groundKey{o.Kind, o.ID}]; ok {
			return ErrActionDenied
		}
	}
	if err = e.InstallGround(objects); err != nil {
		return err
	}
	e.combatEffect(EffectLethal, d.source, p, d.spell, d.applied)
	p.mob.defeat = nil
	if err = e.RemoveEntity(p.id); err != nil {
		return err
	}
	e.population.stats.Pending--
	e.population.stats.Defeats++
	e.confirmDefeat(p)
	return nil
}

type mobDefeatCompletion struct {
	token   MobDefeatToken
	objects []GroundObject
}

func (r mobDefeatCompletion) apply(e *Engine) (struct{}, error) {
	return struct{}{}, e.FinishMobDefeat(r.token, r.objects)
}
func (e *Engine) EnqueueMobDefeat(ctx context.Context, t MobDefeatToken, objects []GroundObject) error {
	r := mobDefeatCompletion{token: t, objects: make([]GroundObject, len(objects))}
	for i, o := range objects {
		r.objects[i] = o.clone()
	}
	_, err := submitOwner(ctx, e, r)
	return err
}
