package sim

func compatibleAmmo(w, q Equipment) bool {
	return w.Kind == EquipWeapon && w.Ranged && (w.Ammo == Arrow || w.Ammo == Bolt) &&
		q.Kind == EquipAmmo && q.Ammo == w.Ammo && q.Min >= 1 && q.Min <= q.Max && q.Max <= 65535 && q.Attack.Weapon&uint32(ResistWeaponPierce) != 0
}
func (l loadout) canShoot() bool {
	return l.armed && l.weaponItem.Hits > 0 && l.ammoItem.ID > 0 && l.ammoItem.Qty > 0 && compatibleAmmo(l.weapon, l.ammo)
}

func projectileBase(rng RNG, w, q Equipment, undead bool) (int, error) {
	if !compatibleAmmo(w, q) {
		return 0, ErrActionDenied
	}
	lo, hi := q.Min, q.Max
	switch {
	case undead && q.Attack.Weapon&uint32(ResistWeaponSilver) != 0:
		lo, hi = 5, 10
	case q.Attack.Weapon&uint32(ResistWeaponNerudite) != 0:
		roll, err := rollBounded(rng, 1, 100)
		if err != nil {
			return 0, err
		}
		if roll <= 10 {
			lo, hi = 3, 8
		}
	}
	n, err := rollBounded(rng, lo, hi)
	if err != nil {
		return 0, err
	}
	return max(0, n+w.DamageMod), nil
}
