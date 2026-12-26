package sim

import (
	"github.com/dlukt/voxilian/internal/world"
	"testing"
)

func TestSpecialWandStrictHitAndKarma(t *testing.T) {
	for _, tc := range []struct {
		proto                 int32
		roll, hp, heal, karma int
	}{
		{4205, 49, 30, 0, 20}, {4205, 50, 40, 0, 20},
		{4214, 49, 34, 5, 18}, {4214, 50, 40, 0, 18},
	} {
		e, p, q, r := wandFight(t, 1)
		p.durable.Items[0].ProtoID = tc.proto
		p.vitals.HP = 25
		extra := 7
		if tc.proto == 4214 {
			extra = 5
		}
		e.rng = d100Rolls(tc.roll, extra)
		tr, err := e.BeginWand(r)
		if err != nil || len(tr.Moves) != 1 || tr.Moves[0].Kind != ModifyItem || tr.Moves[0].Item.Hits != 0 || p.durable.Karma != 20 || int(tr.Players[0].Durable.Karma) != tc.karma {
			t.Fatal(tc, err, tr)
		}
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || p.durable.Items[0].Hits != 0 || int(p.durable.Karma) != tc.karma || q.vitals.HP != tc.hp || p.vitals.HP != 25+tc.heal {
			t.Fatal(err, tc, p.vitals, q.vitals, p.durable)
		}
		if tc.proto == 4214 {
			state, err := DecodeAdvancement(p.durable.Advancement)
			if err != nil || state.KarmaRemainder != 20 {
				t.Fatal(state, err)
			}
		}
		steps(t, e, 40)
		if _, err = e.BeginWand(r); err == nil {
			t.Fatal("spent wand")
		}
	}
}

func TestHealWandBoundaries(t *testing.T) {
	for _, which := range []string{"self", "other", "arena", "full"} {
		e, p, q, r := wandFight(t, 2)
		p.durable.Items[0].ProtoID = 4207
		p.vitals.HP, q.vitals.HP = 25, 39
		switch which {
		case "self":
			r.Target = 0
		case "full":
			q.vitals.HP = 40
		case "arena":
			e.collision = &fakeCollision{flags: func(pos world.Vec3) world.VolumeFlags {
				if pos.X < 0 {
					return world.Arena
				}
				return 0
			}}
		}
		e.rng = d100Rolls(9)
		tr, err := e.BeginWand(r)
		if which == "arena" || which == "full" {
			if err == nil {
				t.Fatal(which)
			}
			continue
		}
		if err != nil {
			t.Fatal(which, err)
		}
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || which == "self" && p.vitals.HP != 35 || which == "other" && q.vitals.HP != 40 {
			t.Fatal(err, which, p.vitals, q.vitals)
		}
	}
}

func TestStaffOfJoltingDisruption(t *testing.T) {
	for _, which := range []string{"break", "skip", "safety", "no_pk", "far"} {
		e, p, b, r := wandFight(t, 2)
		p.durable.Items[0].ProtoID = 4215
		r.Target = 0
		e.rng = d100Rolls(2)
		b.trance = &pendingCast{spell: healingSpell(), duration: 200}
		switch which {
		case "skip":
			e.rng = d100Rolls(1)
		case "safety":
			b.durable.Flags = 0
		case "no_pk":
			e.collision = &fakeCollision{flags: func(world.Vec3) world.VolumeFlags { return world.NoPK }}
		case "far":
			if err := e.relocate(b, world.Vec3{X: 21}); err != nil {
				t.Fatal(err)
			}
		}
		tr, err := e.BeginWand(r)
		if which == "no_pk" {
			if err == nil {
				t.Fatal("used in protected zone")
			}
			continue
		}
		if err != nil || b.trance == nil {
			t.Fatal(which, err)
		}
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil || (b.trance == nil) != (which == "break") || b.vitals.HP != 40 {
			t.Fatal(which, err, b.trance, b.vitals)
		}
		steps(t, e, 59)
		if _, err = e.BeginWand(r); err != ErrCombatCooldown {
			t.Fatal("early jolt", err)
		}
		e.Step()
		if _, err = e.BeginWand(r); err != nil {
			t.Fatal("delayed jolt", err)
		}
	}
}
