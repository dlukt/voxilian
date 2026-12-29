package content_test

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/world"
)

func bestiaryBatch(t *testing.T, first, last uint16) map[uint16]sim.MobProfile {
	t.Helper()
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[uint16]sim.MobProfile{}
	for _, p := range c.Mobs() {
		if p.ID < first || p.ID > last {
			continue
		}
		profiles[p.ID] = p
		if !p.Hostile() || p.Version < 1 || p.Validate() != nil {
			t.Fatalf("invalid creature %+v", p)
		}
		summoned := slices.Contains([]uint16{1009, 1014, 1021, 1049}, p.ID)
		if summoned {
			if len(p.Spawns) != 0 || len(p.Loot) != 0 || p.Flags&sim.MobNoAdvancement == 0 {
				t.Errorf("rewarding or autonomous summon %d", p.ID)
			}
		} else if p.ID == 1027 {
			if len(p.Spawns) != 0 || p.Flags&sim.MobMorphable == 0 {
				t.Error("Giant Rat is reserved for forms and apparitions")
			}
		} else if len(p.Spawns) == 0 {
			t.Errorf("no spawn for %d", p.ID)
		}
		for _, s := range p.Spawns {
			if s.Center.X*s.Center.X+s.Center.Z*s.Center.Z < float64((24+s.Radius)*(24+s.Radius)) || s.Center.Y != 0 {
				t.Errorf("invalid placement %d: %+v", p.ID, s)
			}
		}
		var total int
		for _, drop := range p.Loot {
			total += drop.Chance
		}
		if len(p.Loot) > 0 && total != 10000 {
			t.Errorf("TID %s sums to %d", p.LootTID, total)
		}
		for _, cast := range p.Spells {
			sp, ok := c.CastProfile(cast.ID)
			cost, err := sp.MobManaCost()
			if !ok || err != nil || cost > p.Mana {
				t.Errorf("unavailable spell %d on %d", cast.ID, p.ID)
			}
		}
	}
	if len(profiles) != int(last-first+1) {
		t.Fatalf("missing profiles %d–%d: got %d", first, last, len(profiles))
	}
	return profiles
}

func TestBestiaryAntToFlytrap(t *testing.T) {
	b := bestiaryBatch(t, 1001, 1023)
	if b[1003].Flags&sim.MobChiefSpear == 0 {
		t.Fatal("missing Chieftain spear")
	}
	ant := b[1001]
	if ant.Level != 40 || ant.Karma != -10 || ant.Difficulty != 4 || ant.Flags != sim.MobAggressive|sim.MobSlow|sim.MobWizardKiller|sim.MobMorphable || ant.LootTID != "wimpy_medium" || ant.Attack.Weapon != uint32(sim.ResistWeaponBite) {
		t.Fatal(ant)
	}
	shaman := b[1004]
	if shaman.Attack.Spell != uint32(sim.ResistSpellQuake) || shaman.Attack.Weapon != uint32(sim.ResistWeaponPierce) || shaman.Mana != 14 || !slices.Equal(shaman.Spells, []sim.MobSpell{{ID: 14, Chance: 10}, {ID: 47, Chance: 40}, {ID: 57, Chance: 5}, {ID: 68, Chance: 30}, {ID: 75, Chance: 15}}) {
		t.Fatal(shaman)
	}
	if b[1006].Flags&sim.MobUndead == 0 || b[1018].Flags&sim.MobImmobile == 0 || b[1021].Flags&sim.MobIllusion == 0 {
		t.Fatal("lost inherited or summon traits")
	}
	spider := b[1012]
	if spider.LootTID != "black_spider" || sim.ResolveResistance(spider.Resists, sim.DamageSignature{Spell: uint32(sim.ResistSpellAll)}) != 75 {
		t.Fatal(spider)
	}
}

func TestBestiaryFrogmanToPrincessTroop(t *testing.T) {
	b := bestiaryBatch(t, 1024, 1046)
	if b[1032].Flags&sim.MobIceSpear == 0 || b[1038].Flags&sim.MobRock == 0 {
		t.Fatal("missing missile")
	}
	if b[1031].Flags&sim.MobGuard == 0 {
		t.Fatal("missing guard aggression")
	}
	ghost := b[1026]
	if ghost.Flags&(sim.MobFast|sim.MobUndead|sim.MobIncorporeal) != sim.MobFast|sim.MobUndead|sim.MobIncorporeal || !slices.Equal(ghost.Spells, []sim.MobSpell{{ID: 5, Chance: 25}}) || sim.ResolveResistance(ghost.Resists, sim.DamageSignature{Weapon: uint32(sim.ResistWeaponNonMagic)}) != 90 {
		t.Fatal(ghost)
	}
	rat := b[1027]
	if rat.LootTID != "rat" || !slices.ContainsFunc(rat.Loot, func(d sim.LootEntry) bool { return d.Item == 2 && d.CoinsByLevel && d.Chance == 1000 }) {
		t.Fatal(rat)
	}
	lich := b[1034]
	if lich.Flags&sim.MobLich == 0 || len(lich.Spells) != 0 || b[1037].Flags&sim.MobLupoggKing == 0 || !slices.Equal(b[1037].Spells, []sim.MobSpell{{ID: 14, Chance: 10}}) {
		t.Fatal("boss cast duplicated or missing")
	}
	if lich.Level != 200 || lich.Difficulty != 9 || lich.Karma != -100 || lich.Attack.Spell != uint32(sim.ResistSpellUnholy) || lich.EnchantChance != 10 || lich.EnchantStrength != 10 || lich.Flags&sim.MobHyperAggro == 0 {
		t.Fatal(lich)
	}
	orc := b[1043]
	if orc.LootTID != "orc" || orc.Loot[0].Item != 1014 || orc.Loot[0].Chance != 4000 {
		t.Fatal(orc)
	}
	wizard := b[1045]
	if wizard.Mana != 19 || !slices.Equal(wizard.Spells, []sim.MobSpell{{ID: 39, Chance: 10}, {ID: 68, Chance: 5}, {ID: 102, Chance: 10}, {ID: 117, Chance: 40}, {ID: 168, Chance: 35}}) {
		t.Fatal(wizard)
	}
}

func TestSaltwindEastRoadRatEncounters(t *testing.T) {
	b := bestiaryBatch(t, 1027, 1071)
	young, rat := b[1071], b[1027]
	if len(young.Spawns) != 3 || len(rat.Spawns) != 0 || young.Flags&sim.MobHyperAggro != 0 {
		t.Fatalf("want three separate young rats, got %+v and %+v", young.Spawns, rat.Spawns)
	}
	if young.Level <= 20 || young.Level >= rat.Level || rat.Level != 30 || young.LootTID != rat.LootTID ||
		young.Flags&(sim.MobMorphable|sim.MobNoAdvancement) != 0 || young.Flags&sim.MobAggressive == 0 {
		t.Fatalf("expected a trainable first fight without changing the adult rat or morph pool")
	}
	// A rat can wander to the edge of its disc and see 16 m beyond it
	// (§9.7.7). Leave room between the widest possible sight ranges.
	const sight = 16
	var lastEdge float64
	for i, s := range young.Spawns {
		if s.Count != 1 || s.Center.Z < -2 || s.Center.Z >= 3 || s.Center.X < 24 || s.Center.X >= 173 {
			t.Fatalf("expected a single rat along the east road, got %+v", s)
		}
		if i == 0 && s.Center.X > 48 {
			t.Fatalf("first rat too far from the east gate: %+v", s)
		}
		reach := float64(s.Radius + sight)
		if i > 0 && s.Center.X-reach <= lastEdge {
			t.Fatalf("sight overlaps the preceding encounter at x=%v: %+v", lastEdge, s)
		}
		lastEdge = s.Center.X + reach
	}
}

func TestBestiaryRebelTroopToZombie(t *testing.T) {
	b := bestiaryBatch(t, 1047, 1070)
	if b[1050].Flags&sim.MobRevenant == 0 {
		t.Fatal("missing Revenant immunities")
	}
	queen := b[1059]
	if queen.Level != 165 || queen.Flags&sim.MobImmobile == 0 || queen.Spawns[0].Count != 1 || queen.LootTID != "spider_queen" {
		t.Fatal(queen)
	}
	troll := b[1062]
	// The high-human table has 104 source points. Integer rounding
	// after normalization leaves 16 points for the first row.
	if troll.LootTID != "high_human" || troll.Loot[0].Item != 3002 || troll.Loot[0].Chance != 2500 || troll.Loot[1].Chance != 700 {
		t.Fatal(troll.Loot)
	}
	yeti := b[1069]
	if yeti.Flags&sim.MobOptimalRange == 0 || sim.ResolveResistance(yeti.Resists, sim.DamageSignature{Spell: uint32(sim.ResistSpellFire)}) != -45 || !slices.Equal(yeti.Spells, []sim.MobSpell{{ID: 43, Chance: 50}}) {
		t.Fatal(yeti)
	}
	if !slices.Contains(b[1064].Resists, sim.ResistanceEntry{IsSpell: true, Tag: sim.ResistSpellShock, Value: 110}) {
		t.Fatal(b[1064])
	}
}

type openGround struct{}

func (openGround) SolidAt(world.Vec3) bool                    { return false }
func (openGround) VolumeFlagsAt(world.Vec3) world.VolumeFlags { return 0 }

func TestBestiaryPopulation(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	var monsters []sim.MobProfile
	tables := map[string]bool{}
	items := map[uint16]bool{}
	var rows, casts, innate, profiles int
	for _, m := range c.Mobs() {
		if !m.Hostile() {
			continue
		}
		monsters = append(monsters, m)
		casts += len(m.Spells)
		if m.Flags&(sim.MobLich|sim.MobLupoggKing) != 0 {
			innate++
		}
		if len(m.Spawns) > 0 {
			profiles++
		}
		if m.LootTID != "" && !tables[m.LootTID] {
			tables[m.LootTID] = true
			rows += len(m.Loot)
			for _, d := range m.Loot {
				items[d.Item] = true
			}
		}
	}
	if len(monsters) != 71 || profiles != 66 || len(tables) != 38 || rows != 435 || len(items) != 132 || casts != 35 || innate != 2 {
		t.Fatalf("%d monsters, %d resident profiles, %d tables, %d rows, %d different drops, %d casts, %d innate", len(monsters), profiles, len(tables), rows, len(items), casts, innate)
	}
	observed := map[uint16]int{}
	e, err := sim.NewEngine(sim.EngineConfig{TickHz: 20}, sim.EngineDeps{
		Clock: sim.NewSystemClock(), RNG: rand.New(rand.NewPCG(120, 781)), Collision: openGround{},
		RunGate: sim.RunGateFunc(func(sim.EntityID) bool { return true }), Spells: c.CastProfile,
		WorldEvents: func(ev sim.WorldEvent) {
			if !ev.Removed && ev.Kind == sim.KindHostile {
				observed[ev.Proto]++
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InstallPopulation(monsters); err != nil {
		t.Fatal(err)
	}
	for _, m := range monsters {
		var want int
		for _, s := range m.Spawns {
			want += s.Count
		}
		if observed[m.ID] != want {
			t.Errorf("%d: %d != %d", m.ID, observed[m.ID], want)
		}
	}
	for range 60 {
		e.Step()
	}
	stats := e.Population()
	if stats.Active != 131 || stats.Waiting != 0 || stats.Spawned != 131 || stats.ChaseDecisions == 0 || stats.WanderDecisions == 0 {
		t.Fatal(stats)
	}
}

func TestExposureProfiles(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	var sources, total int
	for _, m := range c.Mobs() {
		if len(m.Exposures) == 0 {
			continue
		}
		sources++
		total += len(m.Exposures)
		switch m.ID {
		case 1005:
			if len(m.Exposures) != 2 || m.Exposures[0].Kind != "palsy" || m.Exposures[1].Kind != "dementia" {
				t.Fatal(m)
			}
		case 1012:
			if m.Exposures[0] != (sim.Exposure{Kind: "poison", OneIn: 10, Amount: 5000, Seconds: 180}) {
				t.Fatal(m)
			}
		case 1017, 1019, 1051, 1057, 1059, 1061, 1070:
		default:
			t.Fatalf("unexpected exposure from %d", m.ID)
		}
		m.Exposures[0].Amount = 0
		if m.Validate() == nil {
			t.Fatal("zero effect")
		}
	}
	if sources != 9 || total != 10 {
		t.Fatal(sources, total)
	}
	for _, m := range c.Mobs() {
		if m.Validate() != nil {
			t.Fatal("mutable catalog")
		}
	}
}

func TestMalformedExposures(t *testing.T) {
	const row = "    exposures: [{kind: poison, amount: 2500, seconds: 180, one_in: 30}]"
	src := sample + creature + row + "\n"
	if _, err := content.Load(manifest(t, src)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"poison", "unknown"}, {"180", "0"}, {"2500", "-1"}, {"one_in: 30", "one_in: 0"}, {"]\n", ", {kind: poison, amount: 2500, seconds: 180, one_in: 5}]\n"}} {
		changed := sample + creature + strings.Replace(row+"\n", bad[0], bad[1], 1)
		if _, err := content.Load(manifest(t, changed)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestInnateSilenceResistance(t *testing.T) {
	for id, m := range bestiaryBatch(t, 1001, 1070) {
		if (m.Flags&sim.MobUnsilenceable != 0) != (id == 1011 || id == 1065) {
			t.Fatalf("profile %d", id)
		}
	}
}

func TestWebImmuneCreatures(t *testing.T) {
	for id, m := range bestiaryBatch(t, 1001, 1070) {
		immune := false
		switch id {
		case 1011, 1012, 1013, 1015, 1020, 1022, 1026, 1033, 1034, 1037, 1050, 1057, 1058, 1059, 1064, 1067, 1069:
			immune = true
		}
		if (m.Flags&sim.MobWebImmune != 0) != immune {
			t.Fatalf("creature %d has wrong web immunity", id)
		}
	}
}

func TestMorphableTemplates(t *testing.T) {
	profiles := bestiaryBatch(t, 1001, 1070)
	allowed := strings.Fields("ant avar avar_chieftain avar_shaman battered_skeleton black_mummy cave_orc centipede cow daemon_skeleton death_spider dusk_rat ent evil_ent evil_twin fungus_beast ghost giant_rat guard lupogg mollusk_monster mummy mummy_no_treasure narthyl_worm orc orc_pit_boss orc_wizard red_ant reflection scorpion shadowbeast skeleton slime snow_rat spectral_mummy spider spider_baby spider_queen thrasher troll tusked_skeleton zombie")
	var got []string
	for id := uint16(1001); id <= 1070; id++ {
		p := profiles[id]
		if p.Flags&sim.MobMorphable != 0 {
			if p.Key == "" {
				t.Fatal(id)
			}
			got = append(got, p.Key)
		}
	}
	if !slices.Equal(got, allowed) {
		t.Fatal(got)
	}
}
