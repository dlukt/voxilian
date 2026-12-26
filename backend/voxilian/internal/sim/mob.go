package sim

import (
	"errors"
	"math"
	"slices"

	"github.com/dlukt/voxilian/internal/world"
)

var ErrMobProfile = errors.New("sim: invalid mob profile")

const MaxPopulation = 16384

type MobTraits uint32

const (
	MobAggressive MobTraits = 1 << iota
	MobFlee
	MobSwitch
	MobRegroup
	MobImmobile
	MobWizardKiller
	MobHyperAggro
	MobOptimalRange
	MobKarmaAggro
	MobUndead
	MobNoAdvancement
	MobIllusion
	MobLawful
	MobSlow
	MobFast
	MobIncorporeal
	MobRevenant
	MobGuard
	MobChiefSpear
	MobIceSpear
	MobRock
	MobLich
	MobLupoggKing
	MobUnsilenceable
	MobWebImmune
	MobMorphable
)

// Exposure describes a possible condition following a landed contact.
// Amount is the poison loss rate or the number of attribute points.
type Exposure struct {
	Kind            string
	OneIn           int `yaml:"one_in"`
	Amount, Seconds int
}

func (x Exposure) valid() bool {
	if x.OneIn < 1 || x.OneIn > 65535 || x.Seconds < 1 || x.Seconds > 86400 || x.Amount <= 0 {
		return false
	}
	switch x.Kind {
	case "poison":
		return x.Amount <= 100000
	case "palsy", "dementia":
		return x.Amount <= 69
	default:
		return false
	}
}

type MobSpell struct {
	ID     uint16
	Chance int
}
type LootEntry struct {
	CoinsByLevel   bool
	Item, Min, Max uint16
	Chance         int // basis points
	Hits           int32
	Equipment      bool
}
type SpawnDisc struct {
	Center                 world.Vec3
	Radius, Count, Respawn int
}
type ShopListing struct {
	ID, Item, Qty uint16
	Price         uint32
}
type MobProfile struct {
	Key                            string
	Exposures                      []Exposure
	Version                        int32
	Bank, Vault                    string
	ID                             uint16
	Role                           string
	Level, Difficulty, Karma, Mana int
	MinDamage, MaxDamage           int
	Attack                         DamageSignature
	Flags                          MobTraits
	Spells                         []MobSpell
	Resists                        []ResistanceEntry
	LootTID                        string
	EnchantChance, EnchantStrength int
	Loot                           []LootEntry
	Spawns                         []SpawnDisc
	Lessons                        []AbilityRef
	Listings                       []ShopListing
}

func (m MobProfile) clone() MobProfile {
	m.Exposures = slices.Clone(m.Exposures)
	m.Spells = slices.Clone(m.Spells)
	m.Resists = slices.Clone(m.Resists)
	m.Loot = slices.Clone(m.Loot)
	m.Spawns = slices.Clone(m.Spawns)
	m.Lessons = slices.Clone(m.Lessons)
	m.Listings = slices.Clone(m.Listings)
	return m
}
func (m MobProfile) Hostile() bool { return m.Role == "hostile" || m.Role == "" }
func validDamageRange(lo, hi int) bool {
	return lo == 0 && hi == 0 || lo > 0 && hi >= lo && hi <= math.MaxUint16
}

const mobMissiles = MobChiefSpear | MobIceSpear | MobRock
const mobBossControls = MobLich | MobLupoggKing

func (m MobProfile) Validate() error {
	if m.Flags&MobMorphable != 0 && (!m.Hostile() || m.Key == "") {
		return ErrMobProfile
	}
	if boss := m.Flags & mobBossControls; boss != 0 && (boss == mobBossControls || !m.Hostile() || m.Flags&mobMissiles != 0) {
		return ErrMobProfile
	}
	if missiles := m.Flags & mobMissiles; missiles != 0 && (missiles&(missiles-1) != 0 || !m.Hostile()) {
		return ErrMobProfile
	}
	if !m.validService() || m.ID == 0 || m.Level < 1 || m.Level > math.MaxInt16 || m.Difficulty < 1 || m.Difficulty > math.MaxInt16 || m.Mana < 0 || m.Mana > math.MaxInt32 ||
		!validDamageRange(m.MinDamage, m.MaxDamage) || m.Flags&(MobFast|MobSlow) == MobFast|MobSlow ||
		m.EnchantChance < 0 || m.EnchantChance > 100 || m.EnchantStrength < 0 || m.EnchantStrength > 100 || m.EnchantChance > 0 && m.EnchantStrength == 0 {
		return ErrMobProfile
	}
	switch m.Role {
	case "", "hostile", "vendor", "trainer", "banker", "priest":
	default:
		return ErrMobProfile
	}
	if (m.LootTID == "") != (len(m.Loot) == 0) || len(m.Loot) > 256 || len(m.Spells) > 256 || len(m.Listings) > 1024 {
		return ErrMobProfile
	}
	if len(m.Exposures) > 3 || !m.Hostile() && len(m.Exposures) > 0 {
		return ErrMobProfile
	}
	for i, x := range m.Exposures {
		if !x.valid() || slices.ContainsFunc(m.Exposures[:i], func(y Exposure) bool { return x.Kind == y.Kind }) {
			return ErrMobProfile
		}
	}
	for _, d := range m.Loot {
		validQuantity := d.Min > 0 && d.Max >= d.Min
		if d.CoinsByLevel {
			validQuantity = d.Min == 0 && d.Max == 0 && !d.Equipment && d.Hits == 0
		}
		if d.Item == 0 || !validQuantity || d.Chance < 1 || d.Chance > 10000 || d.Hits < 0 {
			return ErrMobProfile
		}
	}
	for i, s := range m.Spells {
		if m.Flags&MobLich != 0 && s.ID == 46 || m.Flags&MobLupoggKing != 0 && s.ID == holdSpell {
			return ErrMobProfile
		}
		if s.ID == 0 || s.Chance < 1 || s.Chance > 100 || i > 0 && s.ID <= m.Spells[i-1].ID {
			return ErrMobProfile
		}
	}
	for _, s := range m.Spawns {
		if s.Radius < 0 || s.Radius > 96 || s.Count < 1 || s.Count > 256 || s.Respawn <= 0 || s.Respawn > 86400 {
			return ErrMobProfile
		}
		for _, sign := range []float64{-1, 1} {
			pos := s.Center
			pos.X += sign * float64(s.Radius)
			pos.Z += sign * float64(s.Radius)
			if _, err := world.CellForPosition(pos); err != nil {
				return ErrMobProfile
			}
		}
	}
	return nil
}

// Fuzzy uses the source's asymmetric integer endpoints for odd n.
func fuzzyMob(rng RNG, n int) (int, error) {
	return rollBounded(rng, n-n/4, n-n/4+2*n/4)
}

func RollMobHealth(rng RNG, level int) (int, error) {
	if level < 1 || level > math.MaxInt16 {
		return 0, ErrMobProfile
	}
	if level >= 40 {
		level = 120 * level / 100
	}
	return fuzzyMob(rng, level)
}

func RollMobDamage(rng RNG, level, lo, hi int) (int, error) {
	if level < 1 || level > math.MaxInt16 || !validDamageRange(lo, hi) {
		return 0, ErrMobProfile
	}
	if lo != 0 {
		return rollBounded(rng, lo, hi)
	}
	divisor, err := rollBounded(rng, 10, 15)
	if err != nil {
		return 0, err
	}
	damage, err := fuzzyMob(rng, level/divisor)
	if err != nil {
		return 0, err
	}
	return max(1, damage), nil
}
