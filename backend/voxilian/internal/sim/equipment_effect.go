package sim

import (
	"encoding/json"
	"math"
)

type itemEffect struct {
	Kind  string `json:"kind,omitempty"`
	Power int    `json:"power"`
	Until int64  `json:"until"`
}

func (e *Engine) equipmentNow() int64 {
	if e.deathRuntime.NowSeconds == nil {
		return -1
	}
	return e.deathRuntime.NowSeconds()
}

func (e *Engine) gearEffect(it PlayerInventoryItemState, key string) (itemEffect, bool) {
	if len(it.Enchants) <= 2 {
		return itemEffect{}, false
	}
	var attrs map[string]json.RawMessage
	if json.Unmarshal(it.Enchants, &attrs) != nil {
		return itemEffect{}, false
	}
	return activeAttribute(attrs[key], e.equipmentNow())
}

func activeAttribute(data json.RawMessage, now int64) (itemEffect, bool) {
	var value itemEffect
	if len(data) == 0 || now < 0 || json.Unmarshal(data, &value) != nil || value.Until <= now || value.Power < 0 || value.Power > 99 {
		return itemEffect{}, false
	}
	return value, true
}

func (t *equipmentTarget) enchantable() bool {
	switch t.item.ProtoID {
	case 2008, 2010, 2012, 2013:
		return false
	}
	return t.now >= 0 && t.attrs["shroud"] == nil
}

func (t *equipmentTarget) setEffect(key string, value itemEffect, seconds int) error {
	if t.now < 0 || seconds <= 0 || t.now > math.MaxInt64-int64(seconds) {
		return ErrActionDenied
	}
	value.Until = t.now + int64(seconds)
	t.attrs[key], _ = json.Marshal(value)
	return nil
}

func (e *Engine) enchantmentSeconds(power int) int {
	hours, _ := rollBounded(e.rng, 1, 4)
	return (hours + power/3) * 3600
}
