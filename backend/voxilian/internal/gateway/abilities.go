package gateway

import (
	"cmp"
	"slices"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

// OnAbilityChange runs after the owner has installed a confirmed image.
// A retired presence receives its next full image at recovery.
func (r *FanoutRuntime) OnAbilityChange(v sim.PlayerView) { _ = r.sendAbilities(v) }

func (r *FanoutRuntime) sendAbilities(v sim.PlayerView) error {
	owner := v.Entity.ID
	sid, ok := r.presence.Controller(owner)
	if !ok || !r.isReady(sid) {
		return ErrPresenceNotFound
	}
	h, visible, err := r.presence.VisibleHandle(sid, owner)
	if err != nil || !visible {
		return ErrPresenceNotFound
	}
	d := v.Durable
	group := proto.StatGroup{Entity: uint32(h), Stats: []proto.StatEntry{{StatID: 8, Value: int32(len(d.Spells) + len(d.Skills))}}}
	flush := func() error { return r.privateFrame(sid, proto.OpcodeStatGroup, group.Encode) }
	count := 0
	for i, list := range [][]sim.PlayerAbilityState{d.Spells, d.Skills} {
		rows := slices.Clone(list)
		slices.SortFunc(rows, func(a, b sim.PlayerAbilityState) int { return cmp.Compare(a.ID, b.ID) })
		for _, row := range rows {
			if count == 511 {
				if err := flush(); err != nil {
					return err
				}
				group.Stats = nil
				count = 0
			}
			available := int32(99)
			if slices.Contains(v.Suppressed, sim.AbilityRef{ID: uint16(row.ID), Spell: i == 0}) {
				available = 0
			}
			group.Stats = append(group.Stats, proto.StatEntry{StatID: uint8(9 + i), Value: row.ID}, proto.StatEntry{StatID: 11, Value: int32(row.Ability), Min: 1, Max: 99, CurMax: available})
			count++
		}
	}
	return flush()
}
