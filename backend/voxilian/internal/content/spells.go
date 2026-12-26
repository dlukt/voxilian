package content

import (
	"maps"
	"slices"

	"github.com/dlukt/voxilian/internal/sim"
)

// SpellProfile returns a detached, deterministic cast description. The
// school IDs stay in wire order until sim maps them to its karma domain.
func (c *Catalog) SpellProfile(id uint16) (sim.SpellProfile, bool) {
	row, ok := c.spells[id]
	if !ok {
		return sim.SpellProfile{}, false
	}
	p := sim.SpellProfile{
		Target: row.Target, Drain: row.Drain, DrainMS: row.DrainMS, Hinders: row.Hinders,
		ID: id, School: int(row.Ability.School), Level: int(row.Ability.Level),
		Mana: int(row.Mana), Exertion: int(row.Ability.Exertion), CastMS: int(row.CastMS), MinHP: int(row.MinHP),
		Range: row.Range, Min: row.Min, Max: row.Max, Duration: row.Duration,
		Harmful: row.Harmful, Outlaw: row.Outlaw, Effect: row.Effect, Damage: spellTags[row.Damage],
	}
	if row.FocusBonus != nil {
		bonus := *row.FocusBonus
		p.FocusBonus = &bonus
	}
	for _, proto := range slices.Sorted(maps.Keys(row.Reagents)) {
		p.Reagents = append(p.Reagents, sim.ReagentCost{ProtoID: int32(proto), Qty: int32(row.Reagents[proto])})
	}
	return p, true
}

func (s spell) validParams() bool {
	if !sim.KnownSpellEffect(s.Effect) {
		return false
	}
	switch s.Target {
	case "", "self", "player", "combatant", "mob", "room", "equipment", "ground", "corpse", "wall":
	default:
		return false
	}
	if (s.Drain == 0) != (s.DrainMS == 0) || s.Drain < 0 || s.Drain > 65535 || s.DrainMS < 0 || s.DrainMS > 3600000 {
		return false
	}
	if s.Hinders != 0 && (s.Ability.School != 6 || s.Hinders < 1 || s.Hinders > 6 || s.Target != "room") {
		return false
	}
	return s.FocusBonus == nil || *s.FocusBonus >= 0 && *s.FocusBonus <= 100
}

const slitherbolt = 117

// CastProfile supplies all actors. Spell, SpellProfile and Ability expose
// only player school entries. School zero also fails player preflight.
func (c *Catalog) CastProfile(id uint16) (sim.SpellProfile, bool) {
	if id == slitherbolt {
		return sim.SpellProfile{ID: id, Level: 5, Mana: 10, Range: 32, Min: 12, Max: 19,
			Effect: "attack", Target: "combatant", Harmful: true, Outlaw: true,
			Damage: sim.ResistSpellShock | sim.ResistSpellUnholy}, true
	}
	return c.SpellProfile(id)
}
