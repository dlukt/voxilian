package content

import (
	"fmt"
	"strings"

	"github.com/dlukt/voxilian/internal/sim"
)

// Attack tags select resistances independently of the weapon family.
// A combined signature, e.g. pierce+fire, is one mixed damage event.
func attackSignature(spec string) (sim.DamageSignature, error) {
	var sig sim.DamageSignature
	for _, key := range strings.Split(spec, "+") {
		if tag, ok := weaponTags[key]; ok && sig.Weapon&uint32(tag) == 0 {
			sig.Weapon |= uint32(tag)
		} else if tag, ok := spellTags[key]; ok && sig.Spell&uint32(tag) == 0 {
			sig.Spell |= uint32(tag)
		} else {
			return sig, fmt.Errorf("unknown or duplicate attack %q", key)
		}
	}
	return sig, nil
}

type combatModifiers struct {
	Ammo, Attack          string
	Min, Max, Hit, Damage int
	NoDamage              bool `yaml:"no_damage"`
}

func (m *combatModifiers) project(eq *sim.Equipment) error {
	if m == nil {
		if eq.Ranged || eq.Kind == sim.EquipAmmo {
			return fmt.Errorf("missing ammunition profile")
		}
		return nil
	}
	if m.Hit < 0 || m.Hit > 1000 || m.Damage < -1000 || m.Damage > 1000 {
		return fmt.Errorf("invalid attack modifiers")
	}
	eq.HitMod, eq.DamageMod = m.Hit, m.Damage
	eq.NoDamage = m.NoDamage
	switch m.Ammo {
	case "":
	case "arrow":
		eq.Ammo = sim.Arrow
	case "bolt":
		eq.Ammo = sim.Bolt
	default:
		return fmt.Errorf("invalid ammunition type %q", m.Ammo)
	}
	if m.Attack != "" {
		var err error
		if eq.Attack, err = attackSignature(m.Attack); err != nil {
			return err
		}
	}
	if eq.Kind == sim.EquipAmmo {
		if eq.Ammo == 0 || m.Min < 1 || m.Max < m.Min || m.Max > 65535 || eq.Attack.Weapon&uint32(sim.ResistWeaponPierce) == 0 || m.Hit != 0 || m.Damage != 0 || m.NoDamage {
			return fmt.Errorf("invalid projectile")
		}
		eq.Min, eq.Max = m.Min, m.Max
		return nil
	}
	if m.Min != 0 || m.Max != 0 || eq.Ranged != (eq.Ammo != 0) || eq.Ranged && (eq.InitialHits < 1 || m.Attack != "" || m.NoDamage) {
		return fmt.Errorf("incompatible ranged profile")
	}
	if eq.Kind != sim.EquipWeapon && (m.Attack != "" || m.NoDamage) {
		return fmt.Errorf("unexpected attack tags")
	}
	return nil
}

func (c *Catalog) validateAmmunition() error {
	available := map[string]bool{}
	for _, i := range c.items {
		if i.Kind == "ammo" {
			available[i.Combat.Ammo] = true
		}
	}
	for _, i := range c.items {
		if i.Kind == "weapon" && i.Proficiency == 456 && !available[i.Combat.Ammo] {
			return fmt.Errorf("item %q: no compatible ammunition", i.Record.Key)
		}
	}
	return nil
}
