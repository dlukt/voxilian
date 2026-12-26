package sim

import (
	"encoding/json"
	"math"
	"slices"
)

type PotionResolver func(name string) (proto int32, spellID uint16, ok bool)

type distilledPotion struct {
	Maker    CharacterID `json:"maker"`
	Skill    int         `json:"skill"`
	Potency  int         `json:"potency"`
	Labelled bool        `json:"labelled"`
}

func (e *Engine) distill(a *entity, c *pendingCast) error {
	if c.choice == nil {
		return ErrActionDenied
	}
	roll, _ := RollD100(e.rng)
	proto, id, ok := e.potionRecipe(c.choice.answer)
	target, exists := e.spells(id)
	skill, ability := a.spell(c.spell.ID), a.spell(id)
	if !ok || !exists || target.ID != id || skill < 1 || ability < 1 || target.Level < 1 || target.Level > 6 {
		e.notify(a.id, "You need to know a spell with a potion recipe.")
		return ErrActionDenied
	}
	// The source's second check succeeds strictly ABOVE target ability.
	if roll <= ability {
		e.notify(a.id, "The distillation failed.")
		return ErrActionDenied
	}
	costs := slices.Clone(target.Reagents)
	factor := int32(8 - min(4, max(1, c.power/20)))
	for i, cost := range costs {
		if cost.Qty <= 0 || cost.Qty > math.MaxInt32/factor {
			return ErrActionDenied
		}
		costs[i].Qty *= factor
	}
	plan := e.spellItems(a, a)
	debits, _, err := debitReagents(plan.Players[0].Durable.Items, costs, 0)
	if err != nil {
		e.notify(a.id, "You lack the ingredients for that potion.")
		return err
	}
	for _, d := range debits {
		if err := plan.expend(0, d.ItemID, d.Amount); err != nil {
			return err
		}
	}
	adjust, _ := rollBounded(e.rng, -20, c.power/10)
	potency := min(99, max(20, ability*(skill+1)/100))
	potency -= max(0, target.Level*15-(a.vitals.BaseMaxHP-20))
	attr := distilledPotion{Maker: a.characterID, Skill: skill, Potency: min(99, max(5, potency+adjust)), Labelled: true}
	data, _ := json.Marshal(attr)
	if err := plan.conjure(PlayerInventoryItemState{ProtoID: proto, Qty: 1, Enchants: data}); err != nil {
		e.notify(a.id, "You need room in your pack for the potion.")
		return err
	}
	return e.beginSpellTransfer(a, c, plan)
}
