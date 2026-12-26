package sim

// A receipt may install a new restriction after input admission. Use
// this same predicate on each walking pulse, including held controls.
// Never let walking interrupt an action or make a transaction progress.
func (e *Engine) graceMoveError(p *entity, tick uint32) error {
	if !p.isPlayer {
		return ErrPersistenceUnavailable
	}
	if p.lifeState != PlayerLifeAlive {
		return ErrPlayerNotAlive
	}
	if p.vitals.HP <= 0 || p.pendingDeath != nil || p.penaltyAttempt != nil || p.portalInFlight ||
		p.changeError() != nil || p.restArmed || e.trades[p.id] != nil ||
		p.trance != nil || p.rescueDue != 0 || e.channel(p.id) != nil ||
		p.heldAt(tick) || p.condition("spider_web", tick) != nil ||
		p.condition("fade", tick) != nil || p.condition("mana_focus", tick) != nil {
		return ErrPersistenceUnavailable
	}
	return nil
}
