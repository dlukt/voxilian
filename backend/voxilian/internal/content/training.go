package content

import "github.com/dlukt/voxilian/internal/sim"

func (c *Catalog) Ability(ref sim.AbilityRef) (sim.AbilityProfile, bool) {
	a, ok := c.skills[ref.ID]
	var hp int
	if ref.Spell {
		var s spell
		s, ok = c.spells[ref.ID]
		a, hp = s.Ability, int(s.MinHP)
	}
	if !ok {
		return sim.AbilityProfile{}, false
	}
	return sim.AbilityProfile{Level: int(a.Level), School: int(a.School), Chance: a.Chance, Requisite: a.Requisite, MinHP: hp, Excluded: a.Level > 6 || ref.Spell && ref.ID == c.creation.FreeSpell}, true
}
