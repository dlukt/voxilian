package sim

import (
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

func spokenName(s string) string {
	return cases.Fold().String(norm.NFC.String(strings.TrimSpace(s)))
}

// Compare only public names. Case folding can collapse distinct database
// names, so ambiguous matches must never depend on iteration order.
func (e *Engine) namedPlayer(name string) *entity {
	key := spokenName(name)
	if key == "" {
		return nil
	}
	var found *entity
	for _, id := range e.registry.characters {
		p, err := e.registry.lookup(id)
		if err != nil || p.spokenName != key || p.recoveryRequired || p.lifeState != PlayerLifeAlive || p.vitals.HP <= 0 {
			continue
		}
		if found != nil {
			return nil
		}
		found = p
	}
	return found
}
