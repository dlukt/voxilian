package sim

// A late corpse receipt cannot credit a later trial or the next
// Yeti stage. Capture the precise stage accepted before the blow.
func (e *Engine) captureTrial(p *entity, proto uint16) trialProgress {
	if proto != 1007 && proto != 1069 {
		return trialProgress{}
	}
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil {
		return trialProgress{}
	}
	stage := a.trials["scimitar"]
	if stage.Step == 0 || stage.Credited || (stage.Step == 1) != (proto == 1007) {
		return trialProgress{}
	}
	if now := e.progression.NowMS(); now <= 0 || now >= stage.DeadlineMS {
		return trialProgress{}
	}
	return stage
}

func (a *Advancement) creditTrial(captured trialProgress, now int64) bool {
	if captured.Step == 0 || captured.Credited || now <= 0 || now >= captured.DeadlineMS || a.trials["scimitar"] != captured {
		return false
	}
	captured.Credited = true
	a.trials["scimitar"] = captured
	return true
}
