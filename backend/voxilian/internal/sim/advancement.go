package sim

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
)

var ErrInvalidAdvancement = errors.New("sim: invalid advancement")

const (
	advancementLimit        = 10
	weaponPracticeThreshold = 75
	maxCounter              = 1000000
)

// Advancement is detached from the owner. Retain the unowned members
// in their original numeric precision through every encode.
type Advancement struct {
	KarmaRemainder     int
	ManaNodes          map[uint16]int
	NodeburstDay       *int64
	Points, GainChance int
	DueMS              int64
	Casts              [7]int // schools 1..6
	Swings             int
	Proficiency        uint16
	unlocks            []string
	trials             map[string]trialProgress
	extra              map[string]json.RawMessage
}

func DecodeAdvancement(raw []byte) (Advancement, error) {
	var a Advancement
	if json.Unmarshal(raw, &a.extra) != nil || a.extra == nil {
		return Advancement{}, ErrInvalidAdvancement
	}
	var casts map[string]json.RawMessage
	var nodes map[string]int
	for key, out := range map[string]any{
		"unlocks": &a.unlocks, "lesson_trials": &a.trials,
		"karma_remainder": &a.KarmaRemainder, "mana_nodes": &nodes, "nodeburst_day": &a.NodeburstDay, advPointsKey: &a.Points, advGainKey: &a.GainChance, advTimerDueKey: &a.DueMS,
		"weapon_swings": &a.Swings, "weapon_prof": &a.Proficiency, "school_casts": &casts,
	} {
		value, ok := a.extra[key]
		if !ok {
			continue
		}
		if bytes.Equal(value, []byte("null")) || json.Unmarshal(value, out) != nil || key == advTimerDueKey && a.DueMS <= 0 {
			return Advancement{}, ErrInvalidAdvancement
		}
		delete(a.extra, key)
	}
	for key, value := range casts {
		if len(key) != 1 || key[0] < '1' || key[0] > '6' || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, &a.Casts[key[0]-'0']) != nil {
			return Advancement{}, ErrInvalidAdvancement
		}
	}
	if !a.decodeNodes(nodes) || !a.valid() {
		return Advancement{}, ErrInvalidAdvancement
	}
	return a, nil
}
func (a Advancement) valid() bool {
	if a.KarmaRemainder < -99 || a.KarmaRemainder > 99 || !a.validNodes() || !a.validTrials() || a.Points < 0 || a.Points > advancementLimit || a.DueMS < 0 || a.Swings < 0 || a.Swings > maxCounter || a.Swings > 0 && a.Proficiency == 0 {
		return false
	}
	for _, n := range a.Casts {
		if n < 0 || n > maxCounter {
			return false
		}
	}
	return true
}
func (a Advancement) Encode() ([]byte, error) {
	if !a.valid() {
		return nil, ErrInvalidAdvancement
	}
	fields := make(map[string]any, len(a.extra)+6)
	for k, v := range a.extra {
		fields[k] = v
	}
	fields[advPointsKey], fields[advGainKey] = a.Points, a.GainChance
	if a.unlocks != nil {
		fields["unlocks"] = a.unlocks
	}
	if len(a.trials) > 0 {
		fields["lesson_trials"] = a.trials
	}
	if a.KarmaRemainder != 0 {
		fields["karma_remainder"] = a.KarmaRemainder
	}
	if len(a.ManaNodes) > 0 {
		fields["mana_nodes"] = a.ManaNodes
	}
	if a.NodeburstDay != nil {
		fields["nodeburst_day"] = *a.NodeburstDay
	}
	if a.DueMS > 0 {
		fields[advTimerDueKey] = a.DueMS
	}
	if a.Proficiency != 0 {
		fields["weapon_prof"], fields["weapon_swings"] = a.Proficiency, a.Swings
	}
	casts := make(map[string]int)
	for i, n := range a.Casts {
		if n > 0 {
			casts[strconv.Itoa(i)] = n
		}
	}
	if len(casts) > 0 {
		fields["school_casts"] = casts
	}
	return json.Marshal(fields)
}

// Expire returns true exactly once per active deadline. The caller
// handles optional atrophy using the points prior to this reset.
func (a *Advancement) Expire(nowMS int64) bool {
	if a.DueMS == 0 || nowMS < a.DueMS {
		return false
	}
	a.Points, a.DueMS = 0, 0
	return true
}
func (a *Advancement) Charge(rng RNG, nowMS int64, n int) error {
	if n < 1 || n > advancementLimit-a.Points || nowMS <= 0 || nowMS > math.MaxInt64-1320000 || a.DueMS > 0 && a.DueMS <= nowMS {
		return ErrActionDenied
	}
	if a.DueMS == 0 {
		duration, err := rollBounded(rng, 900000, 1320000)
		if err != nil {
			return err
		}
		a.DueMS = nowMS + int64(duration)
	}
	a.Points += n
	return nil
}

// WeaponPractice stays full while hits can improve a skill. Keep the
// uncapped total in Advancement for the bonus and for saving.
type WeaponPractice struct {
	Proficiency       uint16
	Swings, Threshold int
}

func (a Advancement) WeaponPractice() WeaponPractice {
	return WeaponPractice{
		Proficiency: a.Proficiency,
		Swings:      min(a.Swings, weaponPracticeThreshold),
		Threshold:   weaponPracticeThreshold,
	}
}

// Swing counts an eligible attempt before testing readiness, so a hit
// on swing 75 gets the first chance. Only a gain or proficiency change
// starts practice over.
func (a *Advancement) Swing(rng RNG, stroke, prof uint16, landed bool) (uint16, int, error) {
	if stroke == 0 || prof == 0 {
		return 0, 0, ErrInvalidAdvancement
	}
	if a.Proficiency != prof {
		a.Proficiency, a.Swings = prof, 0
	}
	a.Swings = min(a.Swings+1, maxCounter)
	if !landed || a.Swings < weaponPracticeThreshold {
		return 0, 0, nil
	}
	r, err := RollD100(rng)
	if err != nil {
		return 0, 0, err
	}
	if r > 60 {
		stroke = prof
	}
	return stroke, a.Swings / weaponPracticeThreshold, nil
}

// Improvement holds server-resolved inputs. TargetLevel zero selects
// the non-monster default. Others excludes the ability's school.
type Improvement struct {
	Spell, Hard                                                     bool
	Ability, Requisite, Intellect, Level, Base, Others, TargetLevel int
	Rate, Flag, Faction, SchoolCasts, SwingBonus                    int
}

func (in Improvement) Chances() (int, int, error) {
	if in.Ability < 1 || in.Ability > 99 || min(in.Requisite, in.Intellect) < 1 || max(in.Requisite, in.Intellect) > 70 ||
		in.Level < 1 || in.Level > 6 || in.Base < 0 || in.Base > 100 || in.Others < 0 || in.Others > 60 ||
		in.Rate < 0 || in.Rate > 1000 || min(in.Flag, in.Faction) < -100 || max(in.Flag, in.Faction) > 100 ||
		min(in.SchoolCasts, in.SwingBonus) < 0 || max(in.SchoolCasts, in.SwingBonus) > maxCounter {
		return 0, 0, ErrInvalidAdvancement
	}
	first := in.Base + in.Base*in.Intellect/100 + in.Faction
	first += first * in.Flag / 100
	difficulty := min(150, max(1, in.TargetLevel))
	if in.TargetLevel == 0 {
		difficulty = 60
		if in.Spell {
			difficulty = 75
		}
	}
	factor := max(50, min(100, 2*difficulty-in.Ability+10))
	second := max(5, (60+in.Requisite-10*in.Level-in.Others)*factor/100)
	penalty := 5
	if in.Spell {
		second += in.SchoolCasts / in.Level / 7
		penalty = 4
	} else {
		second += in.SwingBonus
	}
	if in.Ability >= 2*in.Requisite {
		second /= penalty
	}
	second = max(1, second) * in.Rate / 100
	second += second * in.Flag / 100
	if in.Hard {
		second /= 20
	}
	return first, min(99, max(1+in.Requisite/10, second)), nil
}

// Practice updates a proposed image only. A successful use may count
// towards the next improvement even if this window's budget is spent.
func (a *Advancement) Practice(rng RNG, nowMS int64, school int, in Improvement) (int, error) {
	if school < 1 || school > 7 || in.Spell != (school != 7) || a.DueMS > 0 && a.DueMS <= nowMS {
		return 0, ErrInvalidAdvancement
	}
	if in.Spell {
		in.SchoolCasts = min(maxCounter, a.Casts[school]+1)
	}
	first, second, err := in.Chances()
	if err != nil {
		return 0, err
	}
	if in.Spell {
		a.Casts[school] = in.SchoolCasts
	}
	if in.Ability == 99 || a.Points >= advancementLimit {
		return in.Ability, nil
	}
	roll, err := RollD100(rng)
	if err != nil || roll > first {
		return in.Ability, err
	}
	roll, err = rollBounded(rng, 0, 100)
	if err != nil || roll >= second {
		return in.Ability, err
	}
	if err = a.Charge(rng, nowMS, 1); err != nil {
		return 0, err
	}
	if in.Spell {
		a.Casts[school] = 0
	} else if in.SwingBonus > 0 {
		a.Swings = 0
	}
	return in.Ability + 1, nil
}
