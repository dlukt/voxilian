package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func (t *equipmentTarget) bonus() (hit, damage int) {
	_ = json.Unmarshal(t.attrs["hit"], &hit)
	_ = json.Unmarshal(t.attrs["damage"], &damage)
	return hit, damage
}

func (t *equipmentTarget) known(key string) bool {
	var seen bool
	return json.Unmarshal(t.attrs[key], &seen) == nil && seen
}

// Discovery and dispelling are separate outcomes. Only a genuinely
// new discovery can grant practice, and only after the change commits.
func (t *equipmentTarget) reveal(power int) bool {
	if hit, dmg := t.bonus(); (hit != 0 || dmg != 0) && !t.known("identified") {
		t.discovered = true
		t.attrs["identified"] = json.RawMessage("true")
	}
	if t.attrs["curse"] != nil && !t.known("seen_curse") {
		t.discovered = true
		t.attrs["seen_curse"] = json.RawMessage("true")
	}
	if decoy, ok := activeAttribute(t.attrs["artifice"], t.now); ok && 2*decoy.Power < power {
		delete(t.attrs, "artifice")
		return true
	}
	return t.discovered
}

// Only the labels and bounded numeric fields below can reach chat.
// Never include arbitrary strings from the instance in a description.
func (t *equipmentTarget) description(full bool) string {
	parts := []string{fmt.Sprintf("Durability %d/%d", t.item.Hits, t.maximum)}
	if full || t.known("identified") {
		hit, damage := t.bonus()
		if hit != 0 {
			parts = append(parts, fmt.Sprintf("hit %+d", hit))
		}
		if damage != 0 {
			parts = append(parts, fmt.Sprintf("damage %+d", damage))
		}
	}
	if t.attrs["curse"] != nil && (full || t.known("seen_curse")) {
		parts = append(parts, "cursed")
	}
	if t.known("bond") {
		parts = append(parts, "bonded")
	}
	var inherited string
	_ = json.Unmarshal(t.attrs["inheritance"], &inherited)
	switch inherited {
	case "vampirism", "blinding", "paralysis":
		parts = append(parts, inherited)
	}
	if t.attrs["shroud"] != nil {
		parts = append(parts, "shrouded")
	}
	if g, ok := activeAttribute(t.attrs["glow"], t.now); ok {
		parts = append(parts, fmt.Sprintf("light +%d", g.Power))
	}
	if d, ok := activeAttribute(t.attrs["dedication"], t.now); ok {
		switch d.Kind {
		case "enchant_weapon":
			parts = append(parts, "enchanted")
		case "holy_weapon":
			parts = append(parts, "holy")
		case "unholy_weapon":
			parts = append(parts, "unholy")
		}
	}
	if t.item.madeUntil() != 0 {
		parts = append(parts, "temporary")
	}
	if d, ok := activeAttribute(t.attrs["artifice"], t.now); ok {
		if full {
			parts = append(parts, "misdirection")
		} else {
			switch d.Kind {
			case "accuracy":
				parts = append(parts, "hit +50")
			case "force":
				parts = append(parts, "damage +1")
			case "ward":
				parts = append(parts, "shrouded")
			}
		}
	}
	return strings.Join(parts, ", ") + "."
}

type inspectRequest struct {
	owner EntityID
	item  int64
}

func (r inspectRequest) apply(e *Engine) (string, error) {
	p, err := e.itemParticipant(r.owner)
	if err != nil {
		return "", err
	}
	t, err := e.heldEquipment(p, r.item)
	if err != nil {
		return "", err
	}
	return t.description(false), nil
}

func (e *Engine) EnqueueInspect(ctx context.Context, owner EntityID, item int64) (string, error) {
	return submitOwner(ctx, e, inspectRequest{owner, item})
}
