package gateway

import (
	"encoding/json"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func TestLearnedSchoolsWebSocketPG(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []uint16{2, 38, 153, 5, 113, 179} {
		s, ok := c.SpellProfile(id)
		if !ok || s.School != i+1 || len(s.Reagents) == 0 {
			t.Fatal(s)
		}
		t.Run(s.Effect, func(t *testing.T) {
			g := newPairGameWithEquipment(t, false, func(ch *store.NewCharacter) {
				if s.School == 2 {
					ch.Karma = -50
				}
				v, _ := sim.NewPlayerVitals(25)
				if id == 2 {
					v.HP = 7
				}
				ch.Vitals, _ = json.Marshal(v)
				ch.Spells = []store.NewCharacterAbility{{ID: int32(id), Ability: 80}}
				ch.Items = ch.Items[:1]
				if s.School == 6 {
					ch.Items = append(ch.Items, store.NewCharacterItem{ProtoID: 3052, Qty: 1, Slot: "pack"})
					// Also probe an explicitly gated spell with knowledge,
					// instrument and both ingredients already present.
					ch.Spells = append(ch.Spells, store.NewCharacterAbility{ID: 88, Ability: 80})
					ch.Items = append(ch.Items, store.NewCharacterItem{ProtoID: 1017, Qty: 2, Slot: "pack"}, store.NewCharacterItem{ProtoID: 1019, Qty: 1, Slot: "pack"})
				}
				for _, r := range s.Reagents {
					ch.Items = append(ch.Items, store.NewCharacterItem{ProtoID: r.ProtoID, Qty: r.Qty, Slot: "pack"})
				}
			})
			load := func() store.PlayerBootstrapRecoverySnapshot {
				p, err := g.st.LoadPlayerBootstrapRecovery(t.Context(), g.a)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			view := func(peer bool) sim.PlayerStatus {
				sid := g.leftSID
				if peer {
					sid = g.sid
				}
				snap, err := g.presence.Snapshot(sid)
				if err != nil {
					t.Fatal(err)
				}
				p, err := g.eng.EnqueuePlayerView(t.Context(), snap.EntityID)
				if err != nil {
					t.Fatal(err)
				}
				return p.Status
			}
			start := load()
			owned := lastItems(t, g.attacker)
			if id == 179 {
				sendIntent(t, g.left, 104, 1, proto.Cast{Spell: 88}.Encode)
				expectDenial(t, g.attacker, 1, proto.ErrorCodeActionDenied)
				p := load()
				if p.ExpectedRevision != start.ExpectedRevision || len(p.Items) != len(start.Items) || g.attacker.count(210) != 0 {
					t.Fatal("charged gated spell", p)
				}
			}
			cast := proto.Cast{Spell: id}
			if id == 153 {
				cast.Target = owned[1].Item
			}
			if id == 5 {
				cast.Target = g.target
			}
			sendIntent(t, g.left, 104, 2, cast.Encode)
			eventually(t, "caster starts", func() bool { return g.attacker.count(210) > 0 || g.attacker.count(202) > 0 && id != 179 })
			if g.attacker.count(210) == 0 {
				t.Fatal("denied", g.attacker.trace())
			}
			if s.CastMS != 0 {
				g.advance()
			}
			eventually(t, "release", func() bool { return g.attacker.count(210) >= 2 && g.victim.count(210) >= 2 })
			for _, w := range []*wsRecorder{g.attacker, g.victim} {
				var begin, release bool
				for _, f := range w.of(210) {
					_, d, err := proto.DecodeFrame(f.raw)
					if err != nil {
						t.Fatal(err)
					}
					ev, err := proto.DecodeEffect(d)
					if err != nil || ev.Target == 0 {
						t.Fatal(ev, err)
					}
					switch sim.CombatEffect(ev.ID) {
					case sim.EffectCastStarted:
						begin = true
					case sim.EffectCastResolved, sim.EffectHit, sim.EffectHeal:
						release = begin
					default:
						t.Fatal("unexpected effect", ev)
					}
				}
				if !release {
					t.Fatal(w.trace())
				}
			}
			final := load()
			// These ability-80 casters have power above 40 and at most 80.
			wantMana := 20 - (s.Mana - 1)
			var paid sim.PlayerVitals
			if err := json.Unmarshal(final.Vitals, &paid); err != nil || paid.Mana != wantMana || len(final.Items) != len(start.Items)-len(s.Reagents) || final.ExpectedRevision <= start.ExpectedRevision {
				t.Fatal("payment", paid, err, final.Items)
			}
			for _, r := range s.Reagents {
				for _, it := range final.Items {
					if it.ProtoID == r.ProtoID {
						t.Fatal("ingredient retained", it)
					}
				}
				if _, ok := g.presence.ResolveInventory(g.leftSID, NetEntityID(owned[uint16(r.ProtoID)].Item)); ok {
					t.Fatal("spent handle retained", r)
				}
			}
			switch id {
			case 2:
				if view(false).Vitals.HP <= 7 {
					t.Fatal("no healing")
				}
			case 38:
				g.advance()
				if view(false).Perception.LightDelta >= 0 || view(true).Perception.LightDelta >= 0 {
					t.Fatal("unchanged light")
				}
			case 153:
				var attr struct{ Glow struct{ Power int } }
				if err := json.Unmarshal(final.Items[0].Enchants, &attr); err != nil || attr.Glow.Power <= 0 || view(false).Perception.LightDelta != int16(attr.Glow.Power) || view(true).Perception.LightDelta != 0 {
					t.Fatal("glow", attr, view(false), view(true), err)
				}
				light := func(rec *wsRecorder) int {
					for _, frame := range rec.of(proto.OpcodeStat) {
						_, d, err := proto.DecodeFrame(frame.raw)
						if err != nil {
							t.Fatal(err)
						}
						msg, err := proto.DecodeStat(d)
						if err != nil {
							t.Fatal(err)
						}
						if msg.Stat.StatID == 12 {
							return int(msg.Stat.Value)
						}
					}
					return 0
				}
				if light(g.attacker) != 164+attr.Glow.Power || light(g.victim) != 0 {
					t.Fatal("private light", light(g.attacker), light(g.victim))
				}
			case 5:
				if view(true).Vitals.HP >= 20 {
					t.Fatal("target unhurt")
				}
			case 113:
				if view(false).Perception.Effects == 0 || view(true).Perception.Effects == 0 {
					t.Fatal("no flash")
				}
				g.advance()
				if view(false).Perception.Effects != 0 || view(true).Perception.Effects != 0 {
					t.Fatal("flash lingered")
				}
			case 179:
				for range 4 {
					g.advance()
				}
				before := view(false).Vitals.Mana
				g.advance()
				if after := view(false).Vitals.Mana; after != before-s.Drain {
					t.Fatal("song drain", before, after)
				}
			}
		})
	}
}
