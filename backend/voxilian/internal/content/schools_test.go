package content_test

import (
	"maps"
	"testing"

	"github.com/dlukt/voxilian/internal/content"
	"github.com/dlukt/voxilian/internal/sim"
)

type spellTotals struct {
	mana, exertion, castMS, chance      int
	harmful, outlaw, drain, ingredients int
}

// Check every ID against the registrations grouped by school and level,
// including spells withheld from the creation and training selections.
func checkSchool(t *testing.T, school int, levels [6][]uint16, want spellTotals) *content.Catalog {
	t.Helper()
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	var got spellTotals
	seen := map[uint16]bool{}
	for i, ids := range levels {
		available := 0
		for _, id := range ids {
			s, ok := c.SpellProfile(id)
			if seen[id] || !ok || s.ID != id || s.School != school || s.Level != i+1 || s.Target == "" || !sim.KnownSpellEffect(s.Effect) {
				t.Fatalf("school %d level %d spell %d: %+v", school, i+1, id, s)
			}
			seen[id] = true
			a, ok := c.Ability(sim.AbilityRef{ID: id, Spell: true})
			if !ok || a.Requisite != ([7]string{"", "mysticism", "mysticism", "stamina", "mysticism", "intellect", "intellect"})[school] || a.Excluded != (id == 32 || !s.Executable()) || a.MinHP != s.MinHP {
				t.Fatalf("training %d: %+v", id, a)
			}
			if !a.Excluded {
				available++
			}
			v, ok := c.Spell(id)
			if !ok || v.Offered != (i < 2 && id != 32 && s.Executable()) || i < 2 && v.InitialAbility != 10 {
				t.Fatalf("selection %d: %+v", id, v)
			}
			got.mana += s.Mana
			got.exertion += s.Exertion
			got.castMS += s.CastMS
			got.chance += a.Chance
			got.drain += s.Drain
			if s.Harmful {
				got.harmful++
			}
			if s.Outlaw {
				got.outlaw++
			}
			for _, cost := range s.Reagents {
				got.ingredients += int(cost.Qty)
			}
		}
		if n := c.Available(school, i+1); n != available {
			t.Fatalf("level %d count %d want %d", i+1, n, available)
		}
	}
	if got != want {
		t.Fatalf("school %d totals %+v want %+v", school, got, want)
	}
	return c
}

func checkRecipe(t *testing.T, c *content.Catalog, id uint16, want map[int32]int32) sim.SpellProfile {
	t.Helper()
	s, ok := c.SpellProfile(id)
	got := map[int32]int32{}
	for _, cost := range s.Reagents {
		got[cost.ProtoID] = cost.Qty
	}
	if !ok || !maps.Equal(got, want) || len(got) != len(s.Reagents) {
		t.Fatalf("spell %d recipe %v want %v", id, got, want)
	}
	return s
}

func TestShalilleSchool(t *testing.T) {
	c := checkSchool(t, 1, [6][]uint16{
		{2, 125, 132, 148, 154},
		{21, 31, 37, 60, 149},
		{7, 40, 41, 62, 80, 100},
		{26, 27, 44, 72, 119, 161},
		{42, 50, 81, 133, 168},
		{110, 145},
	}, spellTotals{415, 221, 131200, 701, 5, 4, 1, 179})
	r, _ := c.SpellProfile(7)
	if r.Level != 3 || r.Mana != 16 || r.Target != "self" {
		t.Fatal(r)
	}
	major := checkRecipe(t, c, 42, map[int32]int32{4: 5})
	if major.Mana != 20 || major.Target != "player" {
		t.Fatal(major)
	}
	bond := checkRecipe(t, c, 145, map[int32]int32{1015: 50, 1004: 50, 1011: 1})
	if bond.Drain != 1 || bond.DrainMS != 1000 || bond.Target != "equipment" {
		t.Fatal(bond)
	}
}

func TestQorSchool(t *testing.T) {
	c := checkSchool(t, 2, [6][]uint16{
		{35, 38, 124, 152},
		{45, 59, 65, 66},
		{22, 49, 53, 144, 163},
		{47, 85, 114, 118, 147, 167},
		{46, 51, 55, 73, 111, 146},
		{127},
	}, spellTotals{356, 276, 148000, 740, 9, 8, 12, 59})
	drain := checkRecipe(t, c, 22, map[int32]int32{1021: 1})
	if drain.Effect != "drain" || drain.FocusBonus == nil || *drain.FocusBonus != 0 || drain.Range != 4 || drain.Min != 12 || drain.Max != 18 {
		t.Fatal(drain)
	}
	silence := checkRecipe(t, c, 163, map[int32]int32{1003: 2, 1016: 1})
	if silence.Drain != 10 || silence.DrainMS != 1000 || silence.MinHP != 0 || silence.Target != "room" || !silence.Outlaw || !silence.Harmful {
		t.Fatal(silence)
	}
	checkRecipe(t, c, 55, map[int32]int32{1003: 1, 1026: 1, 1016: 1})
}

func TestKraananSchool(t *testing.T) {
	c := checkSchool(t, 3, [6][]uint16{
		{56, 63, 153, 158},
		{11, 17, 61, 116, 130},
		{4, 12, 82, 123, 126, 151},
		{13, 43, 68, 89, 138, 162},
		{39, 54, 74, 134},
		{52, 139},
	}, spellTotals{369, 216, 106600, 610, 2, 2, 2, 82})
	checkRecipe(t, c, 56, nil)
	enchant := checkRecipe(t, c, 61, map[int32]int32{1006: 3, 1014: 1})
	if enchant.Target != "equipment" {
		t.Fatal(enchant)
	}
	bomb := checkRecipe(t, c, 68, map[int32]int32{1020: 2})
	if !bomb.Outlaw || !bomb.Harmful || bomb.Target != "room" {
		t.Fatal(bomb)
	}
	lock := checkRecipe(t, c, 139, map[int32]int32{1012: 4})
	if !lock.Outlaw || lock.Drain != 1 || lock.DrainMS != 1000 {
		t.Fatal(lock)
	}
}

func TestFarenSchool(t *testing.T) {
	c := checkSchool(t, 4, [6][]uint16{
		{23, 30, 150, 156, 157},
		{20, 24, 29, 36, 141},
		{25, 28, 33, 67, 136, 164},
		{5, 58, 128, 165, 166},
		{1, 14, 57, 75, 160},
		{87, 140},
	}, spellTotals{263, 134, 45000, 539, 16, 10, 0, 82})
	bolt := checkRecipe(t, c, 1, map[int32]int32{1002: 2, 1014: 1})
	fire := checkRecipe(t, c, 5, map[int32]int32{1018: 2, 1014: 1})
	for _, p := range []sim.SpellProfile{bolt, fire} {
		if p.Effect != "attack" || p.FocusBonus == nil || *p.FocusBonus != 10 || p.Range != 32 || !p.Harmful || !p.Outlaw {
			t.Fatal(p)
		}
	}
	if bolt.Damage != sim.ResistSpellShock || fire.Damage != sim.ResistSpellFire {
		t.Fatal(bolt, fire)
	}
	shatter := checkRecipe(t, c, 57, map[int32]int32{1018: 3, 1016: 3})
	if shatter.MinHP != 40 {
		t.Fatal(shatter)
	}
}

func TestRiijaSchool(t *testing.T) {
	c := checkSchool(t, 5, [6][]uint16{
		{32, 76, 86, 113, 142},
		{102, 112, 115, 155},
		{77, 99, 106, 107, 129},
		{64, 101, 105},
		{84, 104, 143},
		{103, 135, 169},
	}, spellTotals{294, 254, 83500, 505, 10, 8, 7, 84})
	blink := checkRecipe(t, c, 32, nil)
	if blink.Mana != 15 || blink.CastMS != 10000 || blink.Effect != "blink" || c.Starter().Spells[0].ID != 32 {
		t.Fatal(blink)
	}
	feign := checkRecipe(t, c, 142, map[int32]int32{1023: 1, 1017: 1})
	if feign.MinHP != 0 || feign.Drain != 5 || feign.DrainMS != 5000 {
		t.Fatal(feign)
	}
	listen, _ := c.SpellProfile(155)
	if listen.Drain != 1 || listen.DrainMS != 500 {
		t.Fatal(listen)
	}
}

func TestJalaSchool(t *testing.T) {
	c := checkSchool(t, 6, [6][]uint16{
		{88, 175, 179, 180},
		{122, 170, 171},
		{120, 159, 172, 173, 176},
		{137, 174},
		{131, 177},
		{181},
	}, spellTotals{126, 117, 30000, 279, 7, 0, 68, 30})
	for id, counter := range map[uint16]int{88: 5, 170: 4, 171: 3, 172: 2, 173: 1, 174: 6} {
		song, _ := c.SpellProfile(id)
		if song.Target != "room" || song.Hinders != counter || !song.Harmful || song.Drain != 3 || song.DrainMS != 5000 {
			t.Fatal(song)
		}
	}
	checkRecipe(t, c, 122, nil)
	jig := checkRecipe(t, c, 137, map[int32]int32{1004: 1})
	if jig.MinHP != 30 || jig.Drain != 10 || jig.DrainMS != 5000 {
		t.Fatal(jig)
	}
	crystal := checkRecipe(t, c, 181, map[int32]int32{1020: 1, 1024: 1})
	if crystal.Drain != 2 || crystal.DrainMS != 1000 {
		t.Fatal(crystal)
	}
}

func TestFullManifest(t *testing.T) {
	c, err := content.Load("../../seed")
	if err != nil {
		t.Fatal(err)
	}
	if n := c.Counts().Spells; n != 150 {
		t.Fatalf("registered spells %d", n)
	}
	ingredients := map[int32]int{}
	count, selectable := 0, 0
	active := map[int]int{}
	inactive := map[uint16]string{}
	for id := uint16(1); id <= 181; id++ {
		s, ok := c.SpellProfile(id)
		if !ok {
			continue
		}
		count++
		if s.Executable() {
			active[s.School]++
		} else {
			inactive[id] = s.Effect
		}
		if v, _ := c.Spell(id); v.Offered {
			selectable++
		}
		if s.MinHP != 0 && id != 57 && id != 137 {
			t.Errorf("unexpected HP gate on %d", id)
		}
		for _, cost := range s.Reagents {
			ingredients[cost.ProtoID] += int(cost.Qty)
		}
		if (len(s.Reagents) == 0) != (id == 32 || id == 56 || id == 122) {
			t.Errorf("recipe %d: %v", id, s.Reagents)
		}
	}
	if !maps.Equal(active, map[int]int{1: 29, 2: 26, 3: 26, 4: 28, 5: 23, 6: 11}) || !maps.Equal(inactive, map[uint16]string{88: "truth", 139: "shatterlock", 170: "civility", 171: "conciliation", 172: "sacred_resonance", 173: "profane_resonance", 174: "disharmony"}) {
		t.Fatal("live spell coverage", active, inactive)
	}
	if count != 150 || selectable != 49 {
		t.Fatalf("resolved %d selectable %d", count, selectable)
	}
	want := map[int32]int{4: 31, 1001: 3, 1002: 9, 1003: 9, 1004: 54, 1005: 9, 1006: 44, 1007: 23, 1008: 19, 1009: 17, 1010: 25, 1011: 1, 1012: 11, 1013: 32, 1014: 18, 1015: 61, 1016: 21, 1017: 18, 1018: 25, 1019: 7, 1020: 12, 1021: 8, 1022: 7, 1023: 16, 1024: 13, 1025: 16, 1026: 7}
	if !maps.Equal(ingredients, want) {
		t.Fatalf("ingredient uses: %v", ingredients)
	}
}
