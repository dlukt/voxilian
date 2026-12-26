package gateway

import (
	"errors"
	"math"
	"unicode/utf8"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
	"github.com/dlukt/voxilian/internal/sim"
)

func (r *FanoutRuntime) privateFrame(sid session.ID, opcode uint16, encode func(*proto.Encoder)) error {
	err := r.tryCritical(sid, opcode, func(e *proto.Encoder) error { encode(e); return nil })
	if err != nil {
		r.failRecipient(sid, "private update", err)
	}
	return err
}

// SendInventory publishes authoritative upserts. Validate the entire batch
// before allocating any handles. Even maximum-size slots fit 60 entries
// per frame (12 + 2 + 60*(2+19+1024) < 64 KiB).
func (r *FanoutRuntime) SendInventory(owner sim.EntityID, items []sim.PlayerInventoryItemState) error {
	return r.sendInventory(owner, items, nil)
}

// syncInventory receives a complete committed view. Walk parents first
// so a child in a later 211 never references a future handle.
func (r *FanoutRuntime) syncInventory(view sim.PlayerView) error {
	owner := view.Entity.ID
	items := view.Durable.Items
	var parents map[int64]int64
	if len(view.Contents) > 0 {
		if err := sim.ValidateInventory(items, view.Contents); err != nil {
			return err
		}
		children := make(map[int64][]sim.PlayerInventoryItemState)
		parents = make(map[int64]int64, len(view.Contents))
		for _, c := range view.Contents {
			parents[c.Item.ID] = c.ParentID
			children[c.ParentID] = append(children[c.ParentID], c.Item)
		}
		items = append(make([]sim.PlayerInventoryItemState, 0, len(items)+len(view.Contents)), items...)
		for i := 0; i < len(items); i++ {
			items = append(items, children[items[i].ID]...)
		}
	}
	for _, gone := range r.presence.removedInventory(owner, items) {
		if err := r.RemoveInventory(owner, gone); err != nil {
			return err
		}
	}
	return r.sendInventory(owner, items, parents)
}

func (r *FanoutRuntime) sendInventory(owner sim.EntityID, items []sim.PlayerInventoryItemState, parents map[int64]int64) error {
	for _, it := range items {
		if it.ID <= 0 || it.ProtoID < 1 || it.ProtoID > math.MaxUint16 || it.Qty < 1 || it.Qty > math.MaxUint16 ||
			len(it.Slot) > proto.MaxStringBytes || !utf8.ValidString(it.Slot) {
			return errors.New("gateway: unrepresentable inventory state")
		}
	}
	for len(items) > 0 {
		n := min(60, len(items))
		batch := proto.InventoryDelta{Items: make([]proto.InventoryEntry, 0, n)}
		var sid session.ID
		for _, it := range items[:n] {
			current, h, err := r.presence.inventoryHandle(owner, it.ID, false)
			if err != nil {
				return err
			}
			sid = current
			row := proto.InventoryEntry{Item: uint32(h), Proto: uint16(it.ProtoID), Qty: uint16(it.Qty), Hits: it.Hits, Slot: it.Slot}
			if parent := parents[it.ID]; parent != 0 {
				_, handle, err := r.presence.inventoryHandle(owner, parent, false)
				if err != nil {
					return err
				}
				row.Container = uint32(handle)
				row.Location = proto.InventoryLocationContainer
			}
			batch.Items = append(batch.Items, row)
		}
		if err := r.privateFrame(sid, proto.OpcodeInventoryDelta, batch.Encode); err != nil {
			return err
		}
		items = items[n:]
	}
	return nil
}

func (r *FanoutRuntime) RemoveInventory(owner sim.EntityID, item int64) error {
	sid, h, err := r.presence.inventoryHandle(owner, item, true)
	if err != nil || h == 0 {
		return err
	}
	return r.privateFrame(sid, proto.OpcodeEntityRemove, proto.EntityRemove{Entity: uint32(h)}.Encode)
}

func flagValue(on bool) int32 {
	if on {
		return 1
	}
	return 0
}

// SendStatus sends a full consistent private HUD (§9.6).
func (r *FanoutRuntime) SendStatus(owner sim.EntityID, status sim.PlayerStatus) error {
	sid, ok := r.presence.Controller(owner)
	if !ok || !r.isReady(sid) {
		return ErrPresenceNotFound
	}
	h, ok, err := r.presence.VisibleHandle(sid, owner)
	if err != nil || !ok {
		return ErrPresenceNotFound
	}
	stats, err := statusStats(status)
	if err != nil {
		return err
	}
	msg := proto.StatGroup{Entity: uint32(h), Stats: stats}
	return r.privateFrame(sid, proto.OpcodeStatGroup, msg.Encode)
}

func statusStats(status sim.PlayerStatus) ([]proto.StatEntry, error) {
	v := status.Vitals
	if max(v.HP, v.BaseMaxHP, v.MaxHP, v.Mana, v.MaxMana) > math.MaxInt32 {
		return nil, errors.New("gateway: unrepresentable vitals")
	}
	return append([]proto.StatEntry{
		{StatID: 1, Value: int32(v.HP), Max: int32(v.BaseMaxHP), CurMax: int32(v.MaxHP)},
		{StatID: 2, Value: int32(v.Mana), Max: int32(v.MaxMana), CurMax: int32(v.MaxMana)},
		{StatID: 3, Value: int32(v.Vigor), Min: 1, Max: 200, CurMax: int32(status.RestLimit())},
		{StatID: 4, Value: int32(v.Stomach), Max: 100, CurMax: 100},
		{StatID: 5, Value: flagValue(status.Resting), Max: 1, CurMax: 1},
		{StatID: 6, Value: flagValue(status.Safety), Max: 1, CurMax: 1},
		{StatID: 7, Value: flagValue(v.WindSeconds > 0), Max: 1, CurMax: 1},
	}, perceptionStats(status.Perception)...), nil
}

func perceptionStats(s sim.Perception) []proto.StatEntry {
	return []proto.StatEntry{
		{StatID: 12, Value: int32(s.Light()), Max: 255, CurMax: 255},
		{StatID: 13, Value: int32(s.Effects), Max: 255, CurMax: 255},
	}
}

func (r *FanoutRuntime) OnPerception(owner sim.EntityID, before, after sim.Perception) {
	if before == after {
		return
	}
	sid, ok := r.presence.Controller(owner)
	if !ok || !r.isReady(sid) {
		return
	}
	h, visible, err := r.presence.VisibleHandle(sid, owner)
	if err != nil || !visible {
		return
	}
	old := perceptionStats(before)
	for i, entry := range perceptionStats(after) {
		if entry == old[i] {
			continue
		}
		msg := proto.Stat{Entity: uint32(h), Stat: entry}
		if err := r.privateFrame(sid, proto.OpcodeStat, msg.Encode); err != nil {
			return
		}
	}
}

// OnPlayerVitalsChange publishes only visible field changes. Exertion
// residuals, fractional timers and private metadata never cross the wire.
func (r *FanoutRuntime) OnPlayerVitalsChange(ev sim.PlayerVitalsEvent) {
	sid, ok := r.presence.Controller(ev.EntityID)
	if !ok || !r.isReady(sid) {
		return
	}
	h, visible, err := r.presence.VisibleHandle(sid, ev.EntityID)
	if err != nil || !visible {
		return
	}
	before, err1 := statusStats(sim.PlayerStatus{Vitals: ev.Before, RestReduction: ev.RestReduction})
	after, err2 := statusStats(sim.PlayerStatus{Vitals: ev.After, RestReduction: ev.RestReduction})
	if err := errors.Join(err1, err2); err != nil {
		r.failRecipient(sid, "vitals", err)
		return
	}
	for i, s := range after {
		if s == before[i] {
			continue
		}
		msg := proto.Stat{Entity: uint32(h), Stat: s}
		if err := r.privateFrame(sid, proto.OpcodeStat, msg.Encode); err != nil {
			return
		}
	}
}

// PublishDebits runs only after a committed transaction and owner apply.
func (r *FanoutRuntime) PublishDebits(view sim.PlayerView, debits []sim.StackDebit) error {
	id := view.Entity.ID
	changed := make(map[int64]bool, len(debits))
	for _, debit := range debits {
		if debit.Before == debit.Amount {
			if err := r.RemoveInventory(id, debit.ItemID); err != nil {
				return err
			}
		} else {
			changed[debit.ItemID] = true
		}
	}
	updates := make([]sim.PlayerInventoryItemState, 0, len(changed))
	for _, it := range view.Durable.Items {
		if changed[it.ID] {
			updates = append(updates, it)
		}
	}
	return r.SendInventory(id, updates)
}

// OnNotice is the sim's private service and spell feedback path.
// Resolve the live controller and its handle on every delivery.
func (r *FanoutRuntime) OnNotice(owner sim.EntityID, text string) {
	if len(text) == 0 || len(text) > proto.MaxStringBytes || !utf8.ValidString(text) {
		return
	}
	sid, ok := r.presence.Controller(owner)
	if !ok || !r.isReady(sid) {
		return
	}
	snap, err := r.presence.Snapshot(sid)
	if err != nil || snap.EntityID != owner || snap.OwnNetID == 0 {
		return
	}
	msg := proto.Said{From: uint32(snap.OwnNetID), Channel: 0, Text: text}
	_ = r.privateFrame(sid, proto.OpcodeSaid, msg.Encode)
}
