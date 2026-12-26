package loadtest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
)

func (s *stream) live(op uint16, d *proto.Decoder) error {
	v := &s.state
	switch op {
	case proto.OpcodeReauthOK:
		if _, err := proto.DecodeReauthOK(d); err != nil {
			return err
		}
		v.Reauths++
	case proto.OpcodeEntityCreate:
		m, err := proto.DecodeEntityCreate(d)
		if err != nil {
			return err
		}
		v.Creates++
		return s.add(m.Entity, false)
	case proto.OpcodeEntityMove:
		m, err := proto.DecodeEntityMove(d)
		if err != nil {
			return err
		}
		e, ok := v.Entities[m.Entity]
		if !ok {
			return fmt.Errorf("movement on missing handle %d", m.Entity)
		}
		v.Moves++
		if m.Entity == 1 {
			if m.LastProcessedInputSeq != v.LastInput && !proto.Serial32After(m.LastProcessedInputSeq, v.LastInput) {
				return errors.New("regressing input frontier")
			}
			v.SelfMoves++
			if m.LastProcessedInputSeq != v.LastInput {
				v.InputEchoes++
			}
			if m.Pos != v.Position {
				v.Steps++
			}
			v.LastInput = m.LastProcessedInputSeq
			v.Position = m.Pos
		}
		e.Pos, e.Angle, e.Speed = m.Pos, m.Angle, m.Speed
		v.Entities[m.Entity] = e
	case proto.OpcodeEntityRemove:
		m, err := proto.DecodeEntityRemove(d)
		if err != nil {
			return err
		}
		h := m.Entity
		if h == 1 || v.Entities[h].Entity == 0 && v.Items[h].Item == 0 {
			return fmt.Errorf("unexpected removal %d", h)
		}
		delete(v.Items, h)
		delete(v.Entities, h)
		delete(v.Shops, h)
		s.retired[h] = true
		v.Removes++
	case proto.OpcodeInventoryDelta:
		m, err := proto.DecodeInventoryDelta(d)
		if err != nil {
			return err
		}
		if !s.status || len(m.Items) == 0 {
			return errors.New("invalid inventory order")
		}
		for _, row := range m.Items {
			h := row.Item
			old, ok := v.Items[h]
			if h == 0 || s.retired[h] || v.Entities[h].Entity != 0 || ok && (!s.entered || old.Proto != row.Proto) ||
				row.Qty == 0 || row.Proto == 0 || row.Location != proto.InventoryLocationDirect || row.Container != 0 {
				return fmt.Errorf("invalid test inventory handle %d", h)
			}
			v.Items[h] = row
		}
		v.Inventory++
	case proto.OpcodeStat:
		m, err := proto.DecodeStat(d)
		if err != nil {
			return err
		}
		if v.Entities[m.Entity].Entity == 0 {
			return errors.New("unbound stat")
		}
		if m.Entity == 1 && m.Stat.StatID == 1 {
			v.HP = m.Stat.Value
		}
	case proto.OpcodeStatGroup:
		return s.group(d)
	case proto.OpcodeSaid:
		m, err := proto.DecodeSaid(d)
		if err != nil {
			return err
		}
		if v.Entities[m.From].Entity == 0 {
			return errors.New("unbound speech")
		}
		if m.Channel == sim.ChatSpeech && m.From == 1 && m.Text == "Gifts enabled." {
			v.GiftsEnabled = true
		} else if m.Channel == sim.ChatSpeech {
			v.Speech++
			if m.From == 1 {
				v.OwnSpeech++
			}
		} else if m.From == 1 && m.Channel == 0 {
			if text, ok := strings.CutPrefix(m.Text, "Balance "); ok {
				balance, err := strconv.ParseInt(text, 10, 64)
				if err != nil || balance < 0 {
					return errors.New("invalid balance")
				}
				v.Balance = balance
				v.Balances++
			}
		}
	case proto.OpcodeEffect:
		m, err := proto.DecodeEffect(d)
		if err != nil {
			return err
		}
		if v.Entities[m.Target].Entity == 0 {
			return errors.New("unbound combat effect")
		}
		if m.Target == 1 {
			switch sim.CombatEffect(m.ID) {
			case sim.EffectHit:
				v.Hits++
			case sim.EffectMiss:
				v.Misses++
			case sim.EffectLethal:
				return errors.New("lethal hit in sparring workload")
			}
		}
	default:
		return errors.New("unexpected load protocol message")
	}
	return nil
}

func (s *stream) group(d *proto.Decoder) error {
	m, err := proto.DecodeStatGroup(d)
	if err != nil || s.state.Entities[m.Entity].Entity == 0 || len(m.Stats) == 0 {
		return errors.New("invalid stat group")
	}
	if m.Entity != 1 {
		return nil
	}
	switch m.Stats[0].StatID {
	case 1:
		// All nine private fields are sent together on a status refresh.
		want := []uint8{1, 2, 3, 4, 5, 6, 7, 12, 13}
		if len(m.Stats) != len(want) {
			return errors.New("partial status")
		}
		for i, id := range want {
			if m.Stats[i].StatID != id {
				return errors.New("incorrect status order")
			}
		}
		s.state.HP = m.Stats[0].Value
		s.status = true
	case 8:
		// Our test characters have fewer than 511 skills and spells, so
		// the entire ability list must follow the inventory in one group.
		n := m.Stats[0].Value
		if !s.status || n < 0 || n > 511 || len(m.Stats) != 1+2*int(n) {
			return errors.New("incomplete private baseline")
		}
		for i := 1; i < len(m.Stats); i += 2 {
			if id := m.Stats[i].StatID; id != 9 && id != 10 || m.Stats[i+1].StatID != 11 {
				return errors.New("incomplete ability")
			}
		}
		s.entered = true
	}
	return nil
}
