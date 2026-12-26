package sim

import (
	"context"
	"fmt"
	"math"
	"time"
)

// TrialVisit is a conversation at a specific visible trainer. All
// objective progress and deadlines are resolved by the owner.
type TrialVisit struct {
	Student, Teacher EntityID
	Name             string
}

// TrialReply.Change is nil for a status check. Deliver Text privately
// only after committing any enclosed change.
type TrialReply struct {
	Text   string
	Change *PlayerChange
}

type trialProgress struct {
	Step       int   `json:"step"`
	DeadlineMS int64 `json:"deadline_ms"`
	Credited   bool  `json:"credited,omitempty"`
}

type trialRule struct {
	giver, recipient uint16
	unlock           string
	initialHours     int64
}

func trialFor(name string) (trialRule, bool) {
	switch name {
	case "shalille":
		return trialRule{2001, 2002, "shalille_disciple", 3}, true
	case "qor":
		return trialRule{2002, 2001, "qor_disciple", 2}, true
	case "scimitar":
		return trialRule{2007, 0, "scimitar", 12}, true
	default:
		return trialRule{}, false
	}
}

// ValidTrialName exposes the exact v1 command vocabulary.
func ValidTrialName(name string) bool { _, ok := trialFor(name); return ok }

func (in TrialVisit) Valid() bool {
	return in.Student != 0 && in.Teacher != 0 && ValidTrialName(in.Name)
}

func (a Advancement) validTrials() bool {
	for name, p := range a.trials {
		rule, ok := trialFor(name)
		if !ok || a.unlocked(rule.unlock) || p.Step < 1 || p.DeadlineMS <= 0 {
			return false
		}
		if name == "scimitar" {
			if p.Step > 3 {
				return false
			}
		} else if p.Step > 2 || p.Credited {
			return false
		}
	}
	return true
}

func (r trialRule) objective(p trialProgress) string {
	switch r.giver {
	case 2001:
		return "Deliver Shalille's message to the Qor tutor."
	case 2002:
		return "Deliver Qor's message to the Shalille tutor."
	}
	switch p.Step {
	case 1:
		return "Defeat a Cave Orc and return to the armsmaster."
	case 2:
		return "Defeat a Yeti and return to the armsmaster."
	default:
		return "Defeat a second Yeti and return to the armsmaster."
	}
}

func (r trialRule) hint(p trialProgress, now int64) string {
	seconds := (p.DeadlineMS-now-1)/1000 + 1
	return fmt.Sprintf("%s You have %dh %dm %ds left.", r.objective(p), seconds/3600, seconds/60%60, seconds%60)
}

func (a *Advancement) visit(name string, npc uint16, now int64) (string, bool, error) {
	rule, ok := trialFor(name)
	hour := time.Hour.Milliseconds()
	if !ok || now <= 0 || now > math.MaxInt64-12*hour {
		return "", false, ErrActionDenied
	}
	giver := npc == rule.giver
	if a.unlocked(rule.unlock) {
		if giver {
			return "You have already completed this trial.", false, nil
		}
		return "", false, ErrActionDenied
	}
	p := a.trials[name]
	switch {
	case p.DeadlineMS <= now:
		if !giver {
			return "", false, ErrActionDenied
		}
		if a.trials == nil {
			a.trials = make(map[string]trialProgress)
		}
		p = trialProgress{Step: 1, DeadlineMS: now + rule.initialHours*hour}
		a.trials[name] = p
		return rule.hint(p, now), true, nil
	case !giver:
		if p.Step != 1 || npc != rule.recipient || rule.recipient == 0 {
			return "", false, ErrActionDenied
		}
		a.trials[name] = trialProgress{Step: 2, DeadlineMS: now + 3*hour}
		return "Message delivered. Return to your tutor within three hours.", true, nil
	case name == "scimitar":
		if !p.Credited {
			return rule.hint(p, now), false, nil
		}
		if p.Step < 3 {
			p = trialProgress{Step: p.Step + 1, DeadlineMS: now + 12*hour}
			a.trials[name] = p
			return rule.hint(p, now), true, nil
		}
	case p.Step == 1:
		return rule.hint(p, now), false, nil
	}
	delete(a.trials, name)
	a.unlocks = append(a.unlocks, rule.unlock)
	return "Trial complete. You can now request the advanced lessons.", true, nil
}

func (e *Engine) BeginTrial(in TrialVisit) (TrialReply, error) {
	var out TrialReply
	if !in.Valid() || e.progression.NowMS == nil {
		return out, ErrActionDenied
	}
	p, err := e.combatPlayer(in.Student)
	if err != nil {
		return out, err
	}
	npc, err := e.registry.lookup(in.Teacher)
	if err != nil {
		return out, err
	}
	if npc.trainer == nil || !e.serviceContact(p, npc) {
		return out, ErrActionDenied
	}
	a, err := DecodeAdvancement(p.durable.Advancement)
	if err != nil {
		return out, err
	}
	msg, changed, err := a.visit(in.Name, npc.trainer.proto, e.progression.NowMS())
	if err != nil {
		return out, err
	}
	if !changed {
		return TrialReply{Text: msg}, nil
	}
	after := p.view()
	after.Durable.Advancement, err = a.Encode()
	if err != nil {
		return out, err
	}
	ch, err := p.holdChange(after, p.stomachAnchorTick, nil)
	if err != nil {
		return out, err
	}
	return TrialReply{Text: msg, Change: &ch}, nil
}

func (r TrialVisit) apply(e *Engine) (TrialReply, error) { return e.BeginTrial(r) }
func (e *Engine) EnqueueBeginTrial(ctx context.Context, r TrialVisit) (TrialReply, error) {
	return submitOwner(ctx, e, r)
}
