package sim

import "testing"

func TestMonsterStatsGolden(t *testing.T) {
	for _, tc := range []struct{ level, diff, low, high, rating int }{
		{1, 1, 1, 1, 63}, {25, 2, 19, 31, 195}, {39, 2, 30, 49, 237}, {40, 4, 36, 60, 360}, {75, 5, 68, 113, 525}, {200, 9, 180, 300, 1140}, {500, 10, 450, 750, 1500},
	} {
		for _, draw := range []int{0, tc.high - tc.low} {
			rng := &scriptRNG{vals: []uint64{uint64(draw)}}
			hp, err := RollMobHealth(rng, tc.level)
			rating, e := MonsterRating(tc.level, tc.diff)
			if hp != tc.low+draw || rating != tc.rating || err != nil || e != nil || rng.at != 1 {
				t.Errorf("%+v: HP %d rating %d %v %v", tc, hp, rating, err, e)
			}
		}
	}
}
func TestMonsterDamageGolden(t *testing.T) {
	for _, tc := range []struct {
		level, lo, hi, draws, want int
		rolls                      []uint64
	}{
		{1, 0, 0, 2, 1, []uint64{0}},
		{120, 0, 0, 2, 9, []uint64{0, 0}},
		{120, 0, 0, 2, 10, []uint64{5, 4}},
		{40, 4, 9, 1, 4, []uint64{0}},
		{40, 4, 9, 1, 9, []uint64{5}},
		{80, 5, 5, 1, 5, []uint64{80}},
	} {
		r := &scriptRNG{vals: tc.rolls}
		damage, err := RollMobDamage(r, tc.level, tc.lo, tc.hi)
		if err != nil || damage != tc.want || r.at != tc.draws {
			t.Fatalf("%+v: damage %d, draws %d, %v", tc, damage, r.at, err)
		}
	}
	if _, err := RollMobDamage(&scriptRNG{}, 1, 5, 4); err == nil {
		t.Fatal("inverted range")
	}
}
