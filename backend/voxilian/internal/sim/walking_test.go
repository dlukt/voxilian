package sim

import (
	"errors"
	"testing"

	"github.com/dlukt/voxilian/internal/world"
)

type walkingPolicy struct {
	mode       stepMode
	generation uint64
}

func (p *walkingPolicy) read() (bool, bool, uint64) {
	return p.mode == stepActive, p.mode != stepHeld, p.generation
}

type walkingSink struct {
	moves   []MovementUpdate
	ticks   []uint32
	cutoffs []int
}

func (s *walkingSink) OnMovement(u MovementUpdate) { s.moves = append(s.moves, u) }
func (s *walkingSink) OnMovementTick(tick uint32)  { s.ticks = append(s.ticks, tick) }
func (s *walkingSink) OnMovementCutoff(uint32)     { s.cutoffs = append(s.cutoffs, len(s.moves)) }

func sendControl(e *Engine, id EntityID, intent MoveIntent) (MoveDisposition, error) {
	cmd := ingressMove{id: id, intent: intent, res: make(chan ingressMoveResult, 1)}
	e.executeIngress(cmd)
	r := <-cmd.res
	return r.disp, r.err
}
func walkControl(t *testing.T, e *Engine, id EntityID, seq uint32, dirs uint8) {
	t.Helper()
	if d, err := sendControl(e, id, MoveIntent{InputSeq: seq, HeldDirs: dirs}); err != nil || d != MoveAccepted {
		t.Fatal(d, err)
	}
}

func TestWalkingControlTransitions(t *testing.T) {
	gate := &walkingPolicy{mode: stepActive}
	sink := &walkingSink{}
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read, Movement: sink})
	id := personalPlayer(t, e, 60)
	p := entOf(t, e, id)
	walkControl(t, e, id, 1, MoveDirRight)
	e.runPulse()
	first := p.position
	if first.X <= 0 || p.speed == 0 {
		t.Fatal(p.snapshot())
	}
	walkControl(t, e, id, 2, MoveDirRight)
	gate.mode, gate.generation = stepWalking, 1
	e.runPulse()
	if p.position != first || p.speed != 0 || p.lastProcessedSeq != 1 || p.hasPending || p.activeHeldDirs != 0 {
		t.Fatal("replayed input", p.snapshot())
	}
	if len(sink.moves) != 2 || sink.moves[1].Speed != 0 || sink.moves[1].Tick != 1 || len(sink.cutoffs) != 1 || sink.cutoffs[0] != 2 {
		t.Fatal("unpublished cutoff", sink)
	}
	if d, err := sendControl(e, id, MoveIntent{InputSeq: 2}); err != nil || d != MoveDuplicate {
		t.Fatal("lost frontier", d, err)
	}
	walkControl(t, e, id, 3, MoveDirLeft)
	e.runPulse()
	if p.position.X >= first.X || p.lastProcessedSeq != 3 {
		t.Fatal("walk ignored", p.snapshot())
	}
	gate.mode = stepHeld
	if _, err := sendControl(e, id, MoveIntent{InputSeq: 4}); !errors.Is(err, ErrPersistenceUnavailable) {
		t.Fatal(err)
	}
	e.runPulse()
	if e.CurrentTick() != 3 || p.speed != 0 || len(sink.cutoffs) != 2 || sink.cutoffs[1] != 4 {
		t.Fatal("hold", p.snapshot(), sink)
	}
	// The first observation of recovery can be an input, before any pulse.
	gate.mode = stepActive
	walkControl(t, e, id, 4, MoveDirRight)
	e.runPulse()
	now := p.position
	if now != first || p.lastProcessedSeq != 4 || p.speed == 0 {
		t.Fatal("lost recovery input", p.snapshot())
	}
	gate.generation++ // a full outage between observations
	e.runPulse()
	if p.position != now || p.speed != 0 || len(sink.cutoffs) != 4 {
		t.Fatal("missed outage", p.snapshot(), sink)
	}
}

func TestWalkingParkedControl(t *testing.T) {
	for _, park := range []string{"retire", "migration"} {
		t.Run(park, func(t *testing.T) {
			gate := &walkingPolicy{mode: stepActive}
			e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read})
			id := personalPlayer(t, e, 60)
			p := entOf(t, e, id)
			walkControl(t, e, id, 1, MoveDirRight)
			e.runPulse()
			pos := p.position
			var rollback func()
			if park == "retire" {
				walkControl(t, e, id, 2, MoveDirRight)
				ticket, err := e.BeginRetirement(p.characterID, id, func(CharacterCheckpoint) error { return nil })
				if err != nil {
					t.Fatal(err)
				}
				rollback = func() {
					if err := e.FinishRetirement(ticket, false); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				dst := world.Vec3{X: -1}
				if _, err := e.registry.beginHandoff(id, OwnerRef{Cell: p.cell, Generation: p.generation}, world.CellCoord{X: -1}, dst); err != nil {
					t.Fatal(err)
				}
				walkControl(t, e, id, 2, MoveDirRight)
				rollback = func() { e.registry.abortHandoff(id) }
			}
			gate.mode = stepHeld
			e.runPulse()
			gate.mode = stepActive
			e.runPulse()
			rollback()
			e.runPulse()
			if p.position != pos || p.lastProcessedSeq != 1 || p.speed != 0 {
				t.Fatal("rollback restored stale movement", p.snapshot())
			}
			if d, err := sendControl(e, id, MoveIntent{InputSeq: 2}); d != MoveDuplicate || err != nil {
				t.Fatal(d, err)
			}
		})
	}
}

func TestWalkingEligibility(t *testing.T) {
	for _, state := range []string{"dead", "zero hp", "pending death", "penalty", "portal", "write", "recovery", "rest", "trade", "trance", "channel", "hold", "web", "fade", "focus", "rescue"} {
		t.Run(state, func(t *testing.T) {
			gate := &walkingPolicy{mode: stepWalking}
			e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read})
			id := personalPlayer(t, e, 60)
			p := entOf(t, e, id)
			want := ErrPersistenceUnavailable
			switch state {
			case "dead":
				p.lifeState = PlayerLifeAwaitingRespawn
				want = ErrPlayerNotAlive
			case "zero hp":
				p.vitals.HP = 0
			case "pending death":
				p.pendingDeath = &PendingDeathRuntime{}
			case "penalty":
				p.penaltyAttempt = &penaltyAttemptState{}
			case "portal":
				p.portalInFlight = true
			case "write":
				if _, err := p.holdChange(p.view(), 0, nil); err != nil {
					t.Fatal(err)
				}
			case "recovery":
				p.recoveryRequired = true
			case "rest":
				if err := e.PlayerStartResting(id); err != nil {
					t.Fatal(err)
				}
			case "trade":
				e.trades = map[EntityID]*exchange{id: {}}
			case "trance":
				p.trance = &pendingCast{}
			case "channel":
				e.areas.sources = map[EntityID][]*areaSpell{id: {{period: 1}}}
			case "hold":
				p.hold = &timedSpell{duration: 10}
			case "web":
				p.conditions = map[string]*timedSpell{"spider_web": {duration: 10}}
			case "fade":
				p.conditions = map[string]*timedSpell{"fade": {duration: 10}}
			case "focus":
				p.conditions = map[string]*timedSpell{"mana_focus": {duration: 10}}
			case "rescue":
				p.rescueDue = 10
			}
			before := p.snapshot()
			if _, err := sendControl(e, id, MoveIntent{InputSeq: 1, HeldDirs: MoveDirRight}); !errors.Is(err, want) {
				t.Fatal(err)
			}
			if p.hasAccepted || p.hasPending || p.snapshot() != before {
				t.Fatal(p.snapshot())
			}
		})
	}
}

func TestWalkingRechecksAtConsumption(t *testing.T) {
	gate := &walkingPolicy{mode: stepWalking}
	e := mustEngine(t, 20, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read})
	id := personalPlayer(t, e, 60)
	p := entOf(t, e, id)
	before := p.snapshot()
	walkControl(t, e, id, 1, MoveDirRight)
	if err := e.PlayerStartResting(id); err != nil {
		t.Fatal(err)
	}
	e.runPulse()
	if p.snapshot() != before || p.hasPending || !p.restArmed {
		t.Fatal("moved or canceled rest", p.snapshot())
	}
	if err := e.PlayerStopResting(id); err != nil {
		t.Fatal(err)
	}
	e.runPulse()
	if p.snapshot() != before {
		t.Fatal("replayed blocked input", p.snapshot())
	}
	walkControl(t, e, id, 2, MoveDirRight)
	e.runPulse()
	if p.lastProcessedSeq != 2 || p.position.X <= before.Position.X {
		t.Fatal("ignored valid move", p.snapshot())
	}
}

func TestWalkingHandoff(t *testing.T) {
	for _, wall := range []bool{false, true} {
		gate := &walkingPolicy{mode: stepWalking}
		sink := &walkingSink{}
		collision := &fakeCollision{solid: func(p world.Vec3) bool { return wall && p.X >= 0.6 }, flags: func(p world.Vec3) world.VolumeFlags {
			if p.X > 0 {
				return world.NoCombat
			}
			return 0
		}}
		e := mustEngine(t, 1, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read, Movement: sink, Collision: collision})
		id := fighter(t, e, 13, world.Vec3{X: -1, Z: 5}, 40, PlayerDurableState{})
		p := entOf(t, e, id)
		cost := movementCost{total: 7}
		p.moveCost = cost
		v := p.vitals
		if d, err := sendControl(e, id, MoveIntent{InputSeq: 21, Yaw: 1024, RunFlag: 1, HeldDirs: MoveDirForward}); err != nil || d != MoveAccepted {
			t.Fatal(d, err)
		}
		e.runPulse()
		x, speed := 2.5, uint8(WalkSpeedWire)
		if wall {
			x, speed = 0.5, 0
		}
		if p.position.X != x || p.cell.X != 0 || p.generation != 2 || p.volumeFlags != world.NoCombat || p.speed != speed || p.yaw != 1024 || p.activeRun {
			t.Fatal(wall, p.snapshot())
		}
		if p.moveCost != cost || p.vitals.Exertion != v.Exertion || p.vitals.Vigor != v.Vigor || !p.actedSinceEntry {
			t.Fatal("movement side effects", p.moveCost, p.vitals)
		}
		if len(sink.moves) != 1 || sink.moves[0].Blocked != wall || sink.moves[0].LastProcessedInputSeq != 21 || sink.moves[0].Remapped {
			t.Fatal(sink)
		}
	}
}

func TestWalkingTransportVolumes(t *testing.T) {
	w := liveWorld(t)
	for _, kind := range []string{"gate", "underworld", "leaving gate", "rift", "adjacent cell", "thin crossing", "leaving rift"} {
		t.Run(kind, func(t *testing.T) {
			gate := &walkingPolicy{mode: stepWalking}
			sink := &walkingSink{}
			hz := 20
			if kind == "thin crossing" {
				hz = 1
			}
			e := mustEngine(t, hz, EngineDeps{RNG: newTestRNG(4), Clock: newManualClock(), Policy: gate.read, Movement: sink, Collision: w})
			var pos world.Vec3
			dir := uint8(MoveDirRight)
			blocked := true
			switch kind {
			case "gate":
				pos.X = -85
				dir = MoveDirLeft
			case "underworld":
				pos = world.Vec3{X: 512, Z: -15}
				dir = MoveDirForward
			case "leaving gate":
				pos.X = -85.05
				blocked = false
			default:
				for _, x := range []float64{25, 1.1} {
					if err := e.openRift(GroundObject{ID: 1, Position: world.Vec3{X: x}}, nil); err != nil {
						t.Fatal(err)
					}
				}
				if kind == "adjacent cell" {
					pos.X = -0.05
				}
				if kind == "leaving rift" {
					pos.X = 0.15
					dir = MoveDirLeft
					blocked = false
				}
			}
			// Isolate the transport rule from login placement. A normal
			// login cannot directly enter the underworld.
			player, err := e.AddPlayerEntity(13, pos, testVitals(), testRuntimeInputs())
			if err != nil {
				t.Fatal(err)
			}
			id := player.ID
			walkControl(t, e, id, 1, dir)
			e.runPulse()
			p := entOf(t, e, id)
			if (p.position == pos) != blocked || (p.speed == 0) != blocked || len(sink.moves) != 1 || sink.moves[0].Blocked != blocked || sink.moves[0].Remapped {
				t.Fatal(p.snapshot(), sink)
			}
		})
	}
}

func TestWalkingPhase(t *testing.T) {
	gate := &walkingPolicy{mode: stepWalking}
	sink := &walkingSink{}
	e := mustEngine(t, 20, EngineDeps{RNG: &scriptRNG{}, Clock: newManualClock(), Policy: gate.read, Movement: sink})
	const start = ^uint32(0) - 9
	e.tick.Store(start)
	if err := e.InstallPopulation([]MobProfile{creature(2, 70)}); err != nil {
		t.Fatal(err)
	}
	population := e.Population()
	v := testVitals()
	v.HP = 10
	player, err := e.AddPlayerEntity(78, world.Vec3{}, v, testRuntimeInputs())
	if err != nil {
		t.Fatal(err)
	}
	p := entOf(t, e, player.ID)
	forceHealthDue(t, e, p.id, start+2)
	runtime, _, _ := e.PlayerVitalsRuntimeOf(p.id)
	runtime.ActedSinceEntry = true
	// A serially old sample is allowed and never used as a position.
	if d, err := sendControl(e, p.id, MoveIntent{InputSeq: 1, SampleTick: start - 5000, HeldDirs: MoveDirRight, RunFlag: 1}); err != nil || d != MoveAccepted {
		t.Fatal(d, err)
	}
	for range 1200 {
		e.runPulse()
	}
	public := e.CurrentTick()
	if public != 1190 || e.gameTick() != start || e.elapsedTicks != 0 || e.Population() != population {
		t.Fatal(public, e.gameTick(), e.elapsedTicks, e.Population())
	}
	rt, _, _ := e.PlayerVitalsRuntimeOf(p.id)
	if rt != runtime || p.vitals != v || p.moveCost != (movementCost{}) {
		t.Fatal("gameplay advanced", rt, p.vitals, p.moveCost)
	}
	if p.position.X < 209.999 || p.position.X > 210.001 || len(sink.ticks) != 1200 || sink.ticks[1199] != public || len(sink.moves) != 1200 || sink.moves[1199].Tick != public {
		t.Fatal("walking", p.snapshot(), len(sink.ticks), len(sink.moves))
	}
	for _, id := range []EntityID{1, p.id} {
		samples, err := e.History(id)
		if err != nil || len(samples) != 40 || samples[0].Tick != public-39 || samples[39].Tick != public || samples[39].Position != entOf(t, e, id).position {
			t.Fatal(id, samples, err)
		}
	}
	for _, delta := range []uint32{101, 1 << 31} {
		if _, err := sendControl(e, p.id, MoveIntent{InputSeq: 2, SampleTick: public + delta}); err == nil {
			t.Fatal("invalid tick", delta)
		}
	}
	walkControl(t, e, p.id, 2, MoveDirLeft)
	gate.mode = stepHeld
	pos := p.position
	for range 1200 {
		e.runPulse()
	}
	if e.CurrentTick() != public || e.gameTick() != start || p.speed != 0 || len(sink.ticks) != 1200 || p.position != pos {
		t.Fatal("advanced in hold", p.snapshot())
	}
	gate.mode = stepActive
	e.runPulse()
	if p.position != pos || p.lastProcessedSeq != 1 || p.vitals.HP != 10 || e.elapsedTicks != 1 || e.Population().AttackDecisions != 1 {
		t.Fatal("catch-up or stale input", p.snapshot(), p.vitals, e.Population())
	}
	e.runPulse()
	if p.vitals.HP != 11 || e.gameTick() != start+2 || e.CurrentTick() != public+2 {
		t.Fatal("lost health deadline", p.vitals)
	}
}

func TestWalkingDirectStepAndTradeDeadline(t *testing.T) {
	e, a, b, events := tradePair(t)
	tradeUpdate(t, e, TradeRequest{Action: OpenTrade, Actor: a, Target: b, Items: []int64{8}})
	steps(t, e, 20*120-1)
	gate := &walkingPolicy{mode: stepWalking}
	e.policy = gate.read
	steps(t, e, 1200)
	if len(*events) != 1 || e.trades[a] == nil {
		t.Fatal("canceled trade", *events)
	}
	gate.mode = stepHeld
	public := e.CurrentTick()
	e.Step()
	if e.CurrentTick() != public {
		t.Fatal("held owner advanced")
	}
	gate.mode = stepActive
	e.Step()
	if len(*events) != 2 || (*events)[1].Stage != TradeCanceled {
		t.Fatal("trade was extended", *events)
	}
}
