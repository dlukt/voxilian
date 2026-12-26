package sim

type stepMode uint8

const (
	stepHeld stepMode = iota
	stepWalking
	stepActive
)

type ownerPolicy struct {
	mode       stepMode
	generation uint64
}

// Owner only. One nonblocking read covers the entire decision.
func (e *Engine) samplePolicy() ownerPolicy {
	if e.quiescent {
		return ownerPolicy{mode: stepHeld}
	}
	if e.policy == nil {
		return ownerPolicy{mode: stepActive}
	}
	ready, movement, generation := e.policy()
	mode := stepHeld
	if movement {
		mode = stepWalking
		if ready {
			mode = stepActive
		}
	}
	return ownerPolicy{mode, generation}
}

// Check *after* queueing and the priority pulse. Gameplay that has not
// begun must not run on a stale gateway decision. An accepted write can
// still be delivered once, without replay or a second mailbox.
func (e *Engine) executeIngress(cmd ingressCommand) {
	mode := e.samplePolicy().mode
	if mode != stepActive && !admittedDuringOutage(cmd, mode) {
		cmd.fail(ErrPersistenceUnavailable)
		return
	}
	cmd.execute(e)
}

// Deny new command types by default. Keep the two existing forms of
// typed owner dispatch, each with a small explicit list of exceptions.
func admittedDuringOutage(cmd ingressCommand, mode stepMode) bool {
	switch c := cmd.(type) {
	case ingressMove:
		return mode == stepWalking
	case ingressRemove, ingressImmediateDeathCompletion, ingressPortalCompletion, ingressPortalAbort,
		ingressDeathPenaltyRetryable, ingressDeathPenaltyCompletion:
		return true
	case interface{ mayCompleteDuringOutage() bool }:
		return c.mayCompleteDuringOutage()
	}
	return false
}

func (c ownerCommand[T]) mayCompleteDuringOutage() bool {
	switch any(c.request).(type) {
	case viewRequest, populationRequest: // read-only service inspection
		return true
	case beginRetirement, finishRetirement, checkpointFence, quiesce, resolvePending:
		return true
	case finishChangeRequest, finishSettlement, finishTransfer, mobDefeatCompletion,
		failedDeath, failedPenalty, failedPortal, groundRequest: // durable outcomes
		return true
	}
	return false
}
