package sim

// Inputs are whole units. CalculateKarmaChangeFromAct returns hundredths,
// truncating the cubic term before dividing by the swing denominator.
func karmaDelta(karma, act, swing int, monster bool) int {
	karma = min(100, max(-100, karma))
	act = min(100, max(-100, act))
	if act == 0 || act > 0 && karma > act || act < 0 && karma < act {
		return 0
	}
	d := karma - act
	amount := -(d*d*d/2500 + 5*d) / (11 - min(10, max(1, swing)))
	if monster {
		return min(150, max(-150, amount))
	}
	return amount
}

func (a *Advancement) addKarma(whole int32, delta int) int32 {
	total := min(10000, max(-10000, int64(whole)*100+int64(a.KarmaRemainder)+int64(delta)))
	a.KarmaRemainder = int(total % 100)
	return int32(total / 100)
}

func (k KillCredit) alignmentChange(karma int32) int {
	if !k.KillingBlow || !k.DidDamage || k.Ineligible || k.KarmaAct == 0 {
		return 0
	}
	swing := 10
	if k.Monster {
		swing = 6
	}
	return karmaDelta(int(karma), k.KarmaAct, swing, k.Monster)
}
