package content

import "github.com/dlukt/voxilian/internal/sim"

func (s spell) live() bool {
	return (sim.SpellProfile{Effect: s.Effect}).Executable()
}

func (c *Catalog) Ability(ref sim.AbilityRef) (sim.AbilityProfile, bool) {
	a, ok := c.skills[ref.ID]
	var hp int
	var inactive bool
	if ref.Spell {
		var s spell
		s, ok = c.spells[ref.ID]
		a, hp = s.Ability, int(s.MinHP)
		inactive = !s.live()
	}
	if !ok {
		return sim.AbilityProfile{}, false
	}
	return sim.AbilityProfile{Level: int(a.Level), School: int(a.School), Chance: a.Chance, Requisite: a.Requisite, MinHP: hp, Excluded: inactive || a.Level > 6 || ref.Spell && ref.ID == c.creation.FreeSpell}, true
}

// Available counts eligible definitions at the preceding level,
// including definitions the student has yet to learn.
func (c *Catalog) Available(school, level int) int {
	count := 0
	if school == 7 {
		for _, s := range c.skills {
			if int(s.Level) == level && level <= 6 {
				count++
			}
		}
	} else {
		for id, s := range c.spells {
			if id != c.creation.FreeSpell && s.live() && int(s.Ability.School) == school && int(s.Ability.Level) == level {
				count++
			}
		}
	}
	return count
}

func (c *Catalog) Lessons(proto uint16) []sim.AbilityRef {
	m, ok := c.mobs[proto]
	if !ok || m.Role != "trainer" {
		return nil
	}
	roster := make([]sim.AbilityRef, 0, len(m.Teach)+len(m.Skills))
	for _, id := range m.Teach {
		roster = append(roster, sim.AbilityRef{ID: id, Spell: true})
	}
	for _, id := range m.Skills {
		roster = append(roster, sim.AbilityRef{ID: id})
	}
	return roster
}

func (c *Catalog) ForgetSchool(proto int32) (int, bool) {
	if proto < 1 || proto > 65535 {
		return 0, false
	}
	i, ok := c.items[uint16(proto)]
	return i.School, ok && i.Kind == "potion" && i.School > 0 && i.School <= 7
}
