package sim

const neutralLight = 164

func (e *Engine) roomLight(p *entity) int {
	level := neutralLight
	if f := e.roomAt(p, "light"); f != nil {
		level += 25 + f.power
	}
	if f := e.roomAt(p, "darkness"); f != nil {
		level -= 25 + f.power
	}
	return min(255, max(0, level))
}

func (e *Engine) personalLight(p *entity) int {
	if ward := p.condition("night_vision", e.CurrentTick()); ward != nil {
		return ward.amount
	}
	return 0
}

func (e *Engine) defenderLoadout(attacker, defender *entity) (loadout, error) {
	l, err := e.loadout(defender)
	if err != nil {
		return loadout{}, err
	}
	if shadow := defender.condition("shadow_form", e.CurrentTick()); shadow != nil {
		level := e.roomLight(defender) + e.personalLight(attacker)
		// Adjust the neutral bonus before the total defense is bounded.
		bonus := min(150, max(10, 30+neutralLight-level))
		if bonus != shadow.amount {
			l.defense = append(l.defense, DefenseModifier{DefensePower: bonus - shadow.amount})
		}
	}
	return l, nil
}
