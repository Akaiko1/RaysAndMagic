package status

import "testing"

func TestRefreshNeverShortens(t *testing.T) {
	r := 100
	if !Refresh(&r, 50) || r != 100 {
		t.Fatalf("weak refresh must not shorten: r=%d active", r)
	}
	if !Refresh(&r, 300) || r != 300 {
		t.Fatalf("strong refresh must extend: r=%d", r)
	}
	zero := 0
	if Refresh(&zero, 0) {
		t.Fatal("zero apply on zero clock must stay inactive")
	}
}

func TestRefreshDual(t *testing.T) {
	f, tn := 10, 0
	if !RefreshDual(&f, &tn, 5, 2) || f != 10 || tn != 2 {
		t.Fatalf("dual refresh: f=%d t=%d", f, tn)
	}
	f, tn = 0, 0
	if RefreshDual(&f, &tn, 0, 0) {
		t.Fatal("empty dual apply must stay inactive")
	}
}

func TestRefreshDualRatedPreservesActiveRateOnWeakRefresh(t *testing.T) {
	frames, turns, rate := 361, 4, 120
	if !RefreshDualRated(&frames, &turns, &rate, 120, 1) {
		t.Fatal("weak refresh deactivated the status")
	}
	if frames != 361 || turns != 4 || rate != 120 {
		t.Fatalf("weak refresh changed active contract: frames=%d turns=%d rate=%d", frames, turns, rate)
	}

	if TickTurnRated(&turns, &frames, &rate) {
		t.Fatal("status expired with three turns remaining")
	}
	if frames != 241 || turns != 3 || rate != 120 {
		t.Fatalf("post-refresh TB tick: frames=%d turns=%d rate=%d, want 241/3/120", frames, turns, rate)
	}
}

func TestRefreshDualRatedRecalculatesRateWhenExtended(t *testing.T) {
	frames, turns, rate := 100, 1, 100
	if !RefreshDualRated(&frames, &turns, &rate, 480, 4) {
		t.Fatal("strong refresh deactivated the status")
	}
	if frames != 480 || turns != 4 || rate != 120 {
		t.Fatalf("strong refresh contract: frames=%d turns=%d rate=%d, want 480/4/120", frames, turns, rate)
	}
}

func TestTickFrameRatedCrossClears(t *testing.T) {
	f, tn, rate := 2, 3, 0
	if TickFrameRated(&f, &tn, &rate) {
		t.Fatal("first tick must not expire")
	}
	if !TickFrameRated(&f, &tn, &rate) {
		t.Fatal("second tick must expire")
	}
	if f != 0 || tn != 0 || rate != 0 {
		t.Fatalf("expiry must clear BOTH clocks and the rate: f=%d t=%d rate=%d", f, tn, rate)
	}
	if TickFrameRated(&f, &tn, &rate) {
		t.Fatal("ticking an inactive status must not expire again")
	}
	// TickFrames(n) is n frames: a rated pair, a legacy pair without a rate
	// and an RT-only clock, part spent, spent exactly and overspent.
	for _, start := range []DualClock{{Frames: 360, Turns: 2, Rate: 180}, {Frames: 200, Turns: 3}, {Frames: 90}} {
		for _, n := range []int{0, 1, 61, start.Frames - 1, start.Frames, start.Frames + 7} {
			bulk, single := start, start
			expired := bulk.TickFrames(n)
			singleExpired := false
			for range n {
				singleExpired = single.TickFrame() || singleExpired
			}
			if bulk != single || expired != singleExpired {
				t.Errorf("%+v by %d frames: TickFrames %+v (expired %v), frame by frame %+v (expired %v)", start, n, bulk, expired, single, singleExpired)
			}
		}
	}
}

// TestTickTurnRated pins one TB turn of a rated dual clock: expiry clears both
// clocks and the rate, and a legacy save without a rate derives it.
func TestTickTurnRated(t *testing.T) {
	tests := []struct {
		name                            string
		frames, turns, rate             int
		expired                         bool
		wantFrames, wantTurns, wantRate int
	}{
		{name: "last turn cross-clears", frames: 300, turns: 1, expired: true},
		{name: "single-turn 2s stun expires on its only turn", frames: 120, turns: 1, expired: true},
		{name: "legacy load derives the rate", frames: 200, turns: 2, wantFrames: 100, wantTurns: 1, wantRate: 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, tn, rate := tc.frames, tc.turns, tc.rate
			if got := TickTurnRated(&tn, &f, &rate); got != tc.expired {
				t.Fatalf("expired = %v, want %v", got, tc.expired)
			}
			if f != tc.wantFrames || tn != tc.wantTurns || rate != tc.wantRate {
				t.Fatalf("frames=%d turns=%d rate=%d, want %d/%d/%d",
					f, tn, rate, tc.wantFrames, tc.wantTurns, tc.wantRate)
			}
		})
	}
}

func TestTickDoTFrameCadence(t *testing.T) {
	const tps = 4
	remaining, timer := 3*tps, 0
	ticks, expiries := 0, 0
	for i := 0; i < 3*tps; i++ {
		dealt, exp := TickDoT(&remaining, &timer, 1, tps)
		ticks += dealt
		if exp {
			expiries++
		}
	}
	if ticks != 3 {
		t.Fatalf("3s DoT at 1 tick/s dealt %d ticks", ticks)
	}
	if expiries != 1 || remaining != 0 || timer != 0 {
		t.Fatalf("expiry: n=%d remaining=%d timer=%d", expiries, remaining, timer)
	}
	if dealt, exp := TickDoT(&remaining, &timer, 1, tps); dealt != 0 || exp {
		t.Fatal("inactive DoT must not tick")
	}
}

// TestTickDoTRoundBillsItsWholeSpan: a TB round consumes several seconds of
// duration, so it must deal that many ticks - not one. (The one-tick-per-round
// rule made every DoT 3x weaker in TB than in RT.)
func TestTickDoTRoundBillsItsWholeSpan(t *testing.T) {
	const tps = 60
	remaining, timer := 10*tps, 0
	ticks, exp := TickDoT(&remaining, &timer, 3*tps, tps)
	if exp || remaining != 7*tps || ticks != 3 {
		t.Fatalf("3s round of a 10s DoT: ticks=%d exp=%v remaining=%d, want 3/false/%d", ticks, exp, remaining, 7*tps)
	}

	// A round longer than what the DoT has left bills only the remainder.
	remaining, timer = tps+tps/2, 0 // 1.5s left
	ticks, exp = TickDoT(&remaining, &timer, 3*tps, tps)
	if !exp || remaining != 0 || ticks != 1 {
		t.Fatalf("1.5s remainder: ticks=%d exp=%v remaining=%d, want 1/true/0", ticks, exp, remaining)
	}
}

// TestTickDoTModeParity: the SAME authored duration must deal the same total
// damage whether it burns down frame by frame in RT or three seconds per TB
// round, including a duration that is not a whole multiple of the round.
func TestTickDoTModeParity(t *testing.T) {
	const tps = 60
	for _, seconds := range []int{1, 3, 20, 23, 30, 45} {
		rtRemaining, rtTimer, rtTicks := seconds*tps, 0, 0
		for rtRemaining > 0 {
			dealt, _ := TickDoT(&rtRemaining, &rtTimer, 1, tps)
			rtTicks += dealt
		}
		tbRemaining, tbTimer, tbTicks, rounds := seconds*tps, 0, 0, 0
		for tbRemaining > 0 {
			dealt, _ := TickDoT(&tbRemaining, &tbTimer, 3*tps, tps)
			tbTicks += dealt
			rounds++
			if rounds > seconds+1 {
				t.Fatalf("%ds DoT: TB never expired (%d rounds)", seconds, rounds)
			}
		}
		if rtTicks != seconds || tbTicks != seconds {
			t.Errorf("%ds DoT: RT dealt %d ticks, TB dealt %d - want %d in both", seconds, rtTicks, tbTicks, seconds)
		}
	}
}

func TestClear(t *testing.T) {
	remaining, timer := 500, 30
	Clear(&remaining, &timer)
	if remaining != 0 || timer != 0 {
		t.Fatalf("clear left remaining=%d timer=%d", remaining, timer)
	}
}

func TestRestoreDoTTickTimer(t *testing.T) {
	const tps = 60
	tests := []struct {
		name      string
		remaining int
		saved     int
		want      int
	}{
		{name: "active phase", remaining: 120, saved: 37, want: 37},
		{name: "inactive effect", remaining: 0, saved: 37, want: 0},
		{name: "negative phase", remaining: 120, saved: -1, want: 0},
		{name: "full tick is clamped", remaining: 120, saved: tps, want: tps - 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := RestoreDoTTickTimer(tc.remaining, tc.saved, tps); got != tc.want {
				t.Fatalf("RestoreDoTTickTimer(%d, %d) = %d, want %d",
					tc.remaining, tc.saved, got, tc.want)
			}
		})
	}
}

// TestRatedDualClockNoModeFarm: the user-reported exploit - a 5s/3turn stun,
// 2 turns spent in TB, then a switch to RT must NOT hand back the full 5
// seconds; the frame clock is clamped to the proportional remainder.
func TestRatedDualClockNoModeFarm(t *testing.T) {
	frames, turns, rate := 300, 3, 0

	// Two TB turns: each drains a proportional 100-frame share.
	if TickTurnRated(&turns, &frames, &rate) {
		t.Fatal("stun expired after 1 of 3 turns")
	}
	if TickTurnRated(&turns, &frames, &rate) {
		t.Fatal("stun expired after 2 of 3 turns")
	}
	if turns != 1 || frames != 100 {
		t.Fatalf("after 2 turns: turns=%d frames=%d, want 1/100", turns, frames)
	}

	// Switch to RT: expiry lands exactly 100 frames later, never 300.
	elapsed := 0
	for frames > 0 {
		elapsed++
		if elapsed > 300 {
			t.Fatal("stun never expired in RT")
		}
		if TickFrameRated(&frames, &turns, &rate) {
			break
		}
	}
	if elapsed != 100 {
		t.Fatalf("RT remainder = %d frames, want the proportional 100", elapsed)
	}
	if turns != 0 || frames != 0 || rate != 0 {
		t.Fatalf("expiry must clear everything: turns=%d frames=%d rate=%d", turns, frames, rate)
	}
}

// TestRatedDualClockReverseDirection: spending in RT first must drain the TB
// clock proportionally too (the farm works both ways).
func TestRatedDualClockReverseDirection(t *testing.T) {
	frames, turns, rate := 300, 3, 0
	for i := 0; i < 240; i++ { // ride out 4 of 5 seconds
		if TickFrameRated(&frames, &turns, &rate) {
			t.Fatalf("stun expired early at frame %d", i)
		}
	}
	if turns != 1 {
		t.Fatalf("after 240/300 frames turns=%d, want 1", turns)
	}
	// The last TB turn ends it - both clocks clear.
	if !TickTurnRated(&turns, &frames, &rate) {
		t.Fatalf("final turn must expire the stun (turns=%d frames=%d)", turns, frames)
	}
	if frames != 0 {
		t.Fatalf("expiry left frames=%d", frames)
	}
}

// TestRatedDualClockSingleTurnAuthoring: RT spending keeps the single turn of
// a 2s/1turn stun alive until the frames run out.
func TestRatedDualClockSingleTurnAuthoring(t *testing.T) {
	frames, turns, rate := 120, 1, 0
	for i := 0; i < 60; i++ {
		TickFrameRated(&frames, &turns, &rate)
	}
	if turns != 1 || frames != 60 {
		t.Fatalf("half-spent 2s/1t stun: turns=%d frames=%d, want 1/60", turns, frames)
	}
}
