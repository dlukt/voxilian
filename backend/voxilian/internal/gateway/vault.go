package gateway

import (
	"context"
	"fmt"
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

// Vault handles have their own lookup space. They never enter entity,
// carried-inventory or peer-offer maps and expire with this presence.
type vaultPresentation struct {
	handles []NetEntityID
	roots   map[NetEntityID]sim.VaultClaim
}

func (r *PresenceRegistry) resolveVault(sid session.ID, h NetEntityID) (sim.VaultClaim, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p := r.bySess[sid]
	if p == nil || p.vault == nil {
		return sim.VaultClaim{}, false
	}
	claim, ok := p.vault.roots[h]
	claim.Entries = slices.Clone(claim.Entries)
	return claim, ok
}

// Construct the immutable claims before taking the shared registry
// lock. On success all previous handles are immediately invalid.
func (r *PresenceRegistry) projectVault(sender PresenceSnapshot, v sim.VaultView) ([]NetEntityID, []proto.InventoryEntry, error) {
	if !v.Valid() || int64(v.Owner) != sender.CharacterID {
		return nil, nil, sim.ErrActionDenied
	}
	claims := make(map[int64]sim.VaultClaim, len(v.Roots))
	for _, root := range v.Roots {
		claim, ok := v.Claim(root.ID)
		if !ok {
			return nil, nil, sim.ErrActionDenied
		}
		claims[root.ID] = claim
	}
	children := make(map[int64][]sim.PlayerInventoryItemState)
	for _, c := range v.Contents {
		children[c.ParentID] = append(children[c.ParentID], c.Item)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.bySess[sender.SessionID]
	if p == nil || p.entityID != sender.EntityID || p.characterID != sender.CharacterID {
		return nil, nil, ErrPresenceNotFound
	}
	next := &vaultPresentation{roots: make(map[NetEntityID]sim.VaultClaim, len(v.Roots))}
	entries := make([]proto.InventoryEntry, 0, len(v.Revisions))
	var add func(sim.PlayerInventoryItemState, NetEntityID) error
	add = func(i sim.PlayerInventoryItemState, parent NetEntityID) error {
		h, err := p.allocate()
		if err != nil {
			return err
		}
		next.handles = append(next.handles, h)
		if parent == 0 {
			next.roots[h] = claims[i.ID]
		}
		entries = append(entries, proto.InventoryEntry{Item: uint32(h), Proto: uint16(i.ProtoID), Qty: uint16(i.Qty), Hits: i.Hits, Location: proto.InventoryLocationVault, Container: uint32(parent), Slot: i.Slot})
		for _, c := range children[i.ID] {
			if err := add(c, h); err != nil {
				return err
			}
		}
		return nil
	}
	for _, i := range v.Roots {
		if err := add(i, 0); err != nil {
			return nil, nil, err
		}
	}
	var retired []NetEntityID
	if p.vault != nil {
		retired = p.vault.handles
		slices.Reverse(retired)
	}
	p.vault = next
	return retired, entries, nil
}

func (h *PersonalHandler) vault(ctx context.Context, sender PresenceSnapshot, r sim.ServiceRequest, item NetEntityID) error {
	f, sid := h.Fanout, sender.SessionID
	var claim sim.VaultClaim
	var ok bool
	switch r.Kind {
	case sim.VaultStore:
		r.Item, ok = f.presence.ResolveInventory(sid, item)
		if !ok {
			return invalidHandle()
		}
	case sim.VaultRetrieve:
		claim, ok = f.presence.resolveVault(sid, item)
		if !ok || len(claim.Entries) == 0 {
			return invalidHandle()
		}
		r.Item = claim.Entries[0].ID
	}
	v, err := h.Banker.Vault(ctx, r, claim)
	if err != nil {
		return actionError(err)
	}
	old, entries, err := f.presence.projectVault(sender, v)
	if err != nil {
		return err
	}
	for _, gone := range old {
		if err = f.privateFrame(sid, proto.OpcodeEntityRemove, proto.EntityRemove{Entity: uint32(gone)}.Encode); err != nil {
			return err
		}
	}
	for batch := range slices.Chunk(entries, 60) {
		if err = f.privateFrame(sid, proto.OpcodeInventoryDelta, proto.InventoryDelta{Items: batch}.Encode); err != nil {
			return err
		}
	}
	reply := proto.Said{From: uint32(sender.OwnNetID), Channel: 0, Text: fmt.Sprintf("Vault items %d", len(entries))}
	return f.privateFrame(sid, proto.OpcodeSaid, reply.Encode)
}
