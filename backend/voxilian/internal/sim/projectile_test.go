package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

func rangedEquipment(proto int32) (Equipment, bool) {
	if proto == 10 || proto == 11 {
		w := Equipment{Kind: EquipWeapon, Slot: "hand", Family: WeaponThrust, Quality: WeaponQualityNormal, Proficiency: 456, Ranged: true, Ammo: Arrow, InitialHits: 100, HitMod: 100, DamageMod: 2, Range: 17, SpellMod: -25}
		if proto == 11 {
			w.Ammo = Bolt
		}
		return w, true
	}
	if proto >= 12 && proto <= 16 {
		q := Equipment{Kind: EquipAmmo, Slot: "quiver", Ammo: Arrow, Min: 2, Max: 6, Attack: DamageSignature{Weapon: uint32(ResistWeaponPierce)}}
		switch proto {
		case 12:
			q.Min, q.Max = 1, 5
		case 13:
			q.Attack.Spell = uint32(ResistSpellFire)
		case 14:
			q.Attack.Weapon |= uint32(ResistWeaponSilver)
		case 15:
			q.Attack.Weapon |= uint32(ResistWeaponNerudite)
		case 16:
			q.Ammo = Bolt
		}
		return q, true
	}
	return testEquipment(proto)
}

func TestQuiverAndBowWear(t *testing.T) {
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment})
	items := []PlayerInventoryItemState{gearItem(10, "hand"), reagentStack(13, 13, 200), reagentStack(16, 16, 5)}
	items[0].Hits = 50
	id := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Skills: []PlayerAbilityState{{ID: 402, Ability: 99}}, Items: items})
	p, _ := e.combatPlayer(id)
	l, err := e.loadout(p)
	if err != nil || l.hitMod != 50 || l.spellMod != -25 || l.stroke(p).reach != 17 || l.canShoot() {
		t.Fatalf("%+v %v", l, err)
	}
	defense, _ := l.defenseRating(p, true)
	unparryable, _ := l.defenseRating(p, false)
	if defense != unparryable {
		t.Fatal("bow can parry")
	}
	for _, q := range []int64{13, 16, 16} {
		tr, err := e.BeginItemAction(ItemAction{Kind: EquipItem, Actor: id, Item: q})
		if err != nil {
			t.Fatal(err)
		}
		if err = e.FinishTransfer(TransferReceipt{ID: tr.ID}, ChangeCommitted); err != nil {
			t.Fatal(err)
		}
		l, err = e.loadout(p)
		if err != nil || l.canShoot() != (q == 13) {
			t.Fatal(l, err)
		}
	}
	if l.ammoItem.ID != 0 {
		t.Fatal("quiver not emptied")
	}
}

func TestProjectileBaseDamage(t *testing.T) {
	for _, tc := range []struct {
		proto  int32
		undead bool
		roll   uint64
		want   int
	}{
		{12, false, 0, 3}, {12, false, 4, 7}, {13, false, 4, 8}, {14, false, 0, 4}, {14, true, 0, 7}, {14, true, 5, 12},
		{15, false, 9, 5}, {15, false, 10, 4},
	} {
		w, _ := rangedEquipment(10)
		q, _ := rangedEquipment(tc.proto)
		rng := &scriptRNG{vals: []uint64{tc.roll, 0}}
		got, err := projectileBase(rng, w, q, tc.undead)
		if err != nil || got != tc.want {
			t.Errorf("%+v got %d %v", tc, got, err)
		}
	}
	w, _ := rangedEquipment(11)
	q, _ := rangedEquipment(12)
	if _, err := projectileBase(forceRoll(1), w, q, false); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	w.Ammo = Arrow
	w.DamageMod = -3
	if n, err := projectileBase(forceRoll(1), w, q, false); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestRangedModifiersDoNotUseMeleeFamily(t *testing.T) {
	for _, tc := range []struct {
		hits     int32
		expected int
		eligible bool
	}{{0, 0, false}, {1, 1, true}, {25, 25, true}, {100, 100, true}, {500, 100, true}} {
		e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Equipment: rangedEquipment})
		w := gearItem(11, "hand")
		w.Hits = tc.hits
		q := gearItem(16, "quiver")
		id := fighter(t, e, 1, world.Vec3{}, 40, PlayerDurableState{Items: []PlayerInventoryItemState{w, q}})
		p, _ := e.combatPlayer(id)
		l, err := e.loadout(p)
		if err != nil || l.hitMod != tc.expected || l.canShoot() != tc.eligible {
			t.Fatal(tc, l, err)
		}
		if s := l.stroke(p); s.ability != 425 || s.proficiency != 456 || s.factor != 90 || s.reach != 17 || s.attr != p.combat.Aim {
			t.Fatal(s)
		}
	}
}
