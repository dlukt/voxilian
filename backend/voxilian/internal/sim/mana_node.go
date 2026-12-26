package sim

import (
	"context"
	"encoding/json"
	"math"
	"strconv"

	"github.com/dlukt/voxilian/internal/world"
)

const (
	feyNode       uint16 = 512
	protectedNode uint16 = 2048
	avarNode      uint16 = 4096
)

type ManaNode struct {
	ID        uint16
	Position  world.Vec3
	Alignment int
}

func validNodeID(id uint16) bool { return id != 0 && id <= avarNode && id != 1024 && id&(id-1) == 0 }
func (n ManaNode) Valid() bool {
	return validNodeID(n.ID) && world.ValidatePosition(n.Position) == nil && n.Alignment >= -1 && n.Alignment <= 1 && (n.ID == avarNode || n.Alignment == 0)
}

func (a *Advancement) decodeNodes(raw map[string]int) bool {
	if len(raw) == 0 {
		return true
	}
	a.ManaNodes = make(map[uint16]int, len(raw))
	for k, bonus := range raw {
		id, err := strconv.ParseUint(k, 10, 16)
		if err != nil || strconv.FormatUint(id, 10) != k {
			return false
		}
		a.ManaNodes[uint16(id)] = bonus
	}
	return true
}
func (a Advancement) validNodes() bool {
	if a.NodeburstDay != nil && *a.NodeburstDay < 0 {
		return false
	}
	for id, n := range a.ManaNodes {
		if !validNodeID(id) {
			return false
		}
		if id == feyNode {
			if n%2 != 0 {
				return false
			}
			n /= 2
		}
		if n < 3 || n > 10 {
			return false
		}
	}
	return true
}

func (e *Engine) AddManaNode(n ManaNode) (EntitySnapshot, error) {
	if !n.Valid() || e.collision.SolidAt(n.Position) || e.collision.VolumeFlagsAt(n.Position)&world.NoMagic != 0 {
		return EntitySnapshot{}, ErrActionDenied
	}
	for _, old := range e.manaNodes {
		if old.ID == n.ID {
			return EntitySnapshot{}, ErrActionDenied
		}
	}
	snap, err := e.AddEntity(n.Position)
	if err != nil {
		return EntitySnapshot{}, err
	}
	if e.manaNodes == nil {
		e.manaNodes = make(map[EntityID]ManaNode)
	}
	e.manaNodes[snap.ID] = n
	e.nodeEvent(snap.ID, n, false)
	return snap, nil
}
func (e *Engine) nodeEvent(id EntityID, n ManaNode, removed bool) {
	if e.worldEvents != nil {
		e.worldEvents(WorldEvent{Entity: id, Kind: KindManaNode, Proto: n.ID, Position: n.Position, Tick: e.CurrentTick(), Removed: removed})
	}
}

func (e *Engine) BeginMeld(actor, node EntityID) (PlayerChange, error) {
	p, err := e.combatPlayer(actor)
	if err != nil {
		return PlayerChange{}, err
	}
	n, ok := e.manaNodes[node]
	if !ok || p.heldAt(e.CurrentTick()) || p.trance != nil || int64(p.durable.Karma)*int64(n.Alignment) < 0 {
		return PlayerChange{}, ErrActionDenied
	}
	b, err := e.registry.lookup(node)
	if err != nil || b.position != n.Position {
		return PlayerChange{}, ErrActionDenied
	}
	check, err := e.checkTarget(p, b, TargetCheck{Magic: true, Reach: 3})
	if err != nil || !check.ClearSight || check.DistanceSquared >= 9 {
		return PlayerChange{}, ErrActionDenied
	}
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil || a.ManaNodes[n.ID] != 0 {
		return PlayerChange{}, ErrActionDenied
	}
	kind := NodeStandard
	if n.ID == feyNode {
		kind = NodeDouble
	}
	bonus, err := NodeManaBonus(kind, p.runtimeInputs.EffectiveMysticism)
	if err != nil {
		return PlayerChange{}, err
	}
	after := p.view()
	v, _, err := AdjustMaxMana(p.vitals, bonus)
	if err != nil || v.MaxMana > math.MaxInt32 {
		return PlayerChange{}, ErrActionDenied
	}
	if a.ManaNodes == nil {
		a.ManaNodes = make(map[uint16]int)
	}
	a.ManaNodes[n.ID] = bonus
	after.Durable.Advancement, err = a.Encode()
	if err != nil {
		return PlayerChange{}, err
	}
	after.Status.Vitals = v
	return p.holdChange(after, p.stomachAnchorTick, nil)
}

type meldRequest struct{ actor, node EntityID }

func (r meldRequest) apply(e *Engine) (PlayerChange, error) { return e.BeginMeld(r.actor, r.node) }
func (e *Engine) EnqueueBeginMeld(ctx context.Context, actor, node EntityID) (PlayerChange, error) {
	return submitOwner(ctx, e, meldRequest{actor, node})
}

func validateRecoveredNodes(boot PlayerRecoveryBootstrap) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(boot.Durable.Advancement, &fields) != nil || fields["mana_nodes"] == nil && fields["nodeburst_day"] == nil {
		// Existing bootstrap validation owns all unrelated fields.
		return nil
	}
	state, err := DecodeAdvancement(boot.Durable.Advancement)
	if err != nil {
		return err
	}
	available := boot.Vitals.MaxMana
	for _, bonus := range state.ManaNodes {
		if available <= bonus {
			return ErrInvalidAdvancement
		}
		available -= bonus
	}
	return nil
}
