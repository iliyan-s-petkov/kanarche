package alert

import (
	"testing"
	"time"
)

type step struct {
	value        float64
	isNew, quiet bool
	send         bool
}

func run(t *testing.T, side Side, limit, need int, steps []step) SideState {
	t.Helper()
	var st SideState
	for i, s := range steps {
		var send bool
		st, send = Step(side, limit, need, st, Reading{Value: s.value}, s.isNew, s.quiet)
		if send != s.send {
			t.Fatalf("step %d (%v): send = %v, want %v, state %+v", i, s.value, send, s.send, st)
		}
		// The caller clears Pending after a successful send.
		if send {
			st.Pending = false
		}
	}
	return st
}

func TestStep(t *testing.T) {
	n := func(v float64, send bool) step { return step{value: v, isNew: true, send: send} }
	q := func(v float64) step { return step{value: v, isNew: true, quiet: true} }
	old := func(v float64, send bool) step { return step{value: v, send: send} }
	for name, tc := range map[string]struct {
		side        Side
		limit, need int
		steps       []step
	}{
		"starting past the limit sends nothing": {High, 50, 2, []step{n(60, false), n(60, false), n(60, false)}},
		"two readings in a row":                 {High, 50, 2, []step{n(10, false), n(60, false), n(60, true), n(60, false)}},
		"at the limit is not past":              {High, 50, 2, []step{n(10, false), n(50, false), n(50, false)}},
		"streak resets":                         {High, 50, 2, []step{n(10, false), n(60, false), n(40, false), n(60, false)}},
		"the same reading does not count twice": {High, 50, 2, []step{n(10, false), n(60, false), old(60, false), old(60, false)}},
		"one reading for official stations":     {High, 50, 1, []step{n(10, false), n(60, true)}},
		"no repeat inside the margin":           {High, 50, 1, []step{n(10, false), n(60, true), n(46, false), n(60, false)}},
		"re-armed at 10% below":                 {High, 50, 1, []step{n(10, false), n(60, true), n(45, false), n(60, true)}},
		"low side":                              {Low, 30, 2, []step{n(40, false), n(29, false), n(29, true)}},
		"low: no repeat inside the margin":      {Low, 30, 1, []step{n(40, false), n(20, true), n(32.9, false), n(20, false)}},
		"low: re-armed at exactly 10% above":    {Low, 30, 1, []step{n(40, false), n(20, true), n(33, false), n(20, true)}},
		"quiet hours send one after they end":   {High, 50, 1, []step{n(10, false), q(60), q(70), old(70, true), old(70, false)}},
		"quiet hours, value back inside":        {High, 50, 1, []step{n(10, false), q(60), q(48), n(48, false), n(60, false)}},
	} {
		t.Run(name, func(t *testing.T) { run(t, tc.side, tc.limit, tc.need, tc.steps) })
	}
}

func TestStepKeepsPendingUntilSent(t *testing.T) {
	st := SideState{Known: true, Armed: true}
	st, send := Step(High, 50, 1, st, Reading{Value: 60}, true, false)
	if !send || !st.Pending {
		t.Fatalf("send = %v, state %+v", send, st)
	}
	if st, send = Step(High, 50, 1, st, Reading{Value: 60}, false, false); !send || !st.Pending {
		t.Fatalf("retry: send = %v, state %+v", send, st)
	}
}

func TestQuietActive(t *testing.T) {
	night := &Quiet{From: 22 * 60, To: 7 * 60}
	for _, tc := range []struct {
		utc  string
		want bool
	}{
		// Winter, UTC+2.
		{"2026-03-28T19:59:00Z", false}, {"2026-03-28T20:00:00Z", true},
		// Summer time starts on 29 March 2026, so 07:00 in Sofia is 04:00 UTC.
		{"2026-03-29T03:59:00Z", true}, {"2026-03-29T04:00:00Z", false},
		{"2026-03-29T18:59:00Z", false}, {"2026-03-29T19:00:00Z", true},
		// And ends on 25 October 2026.
		{"2026-10-25T04:59:00Z", true}, {"2026-10-25T05:00:00Z", false},
	} {
		at, err := time.Parse(time.RFC3339, tc.utc)
		if err != nil {
			t.Fatal(err)
		}
		if got := night.Active(at); got != tc.want {
			t.Errorf("Active(%s) = %v, want %v", tc.utc, got, tc.want)
		}
	}
	day := &Quiet{From: 9 * 60, To: 17 * 60}
	noon := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if !day.Active(noon) || day.Active(noon.Add(6*time.Hour)) {
		t.Error("same-day window is wrong")
	}
	var none *Quiet
	if none.Active(noon) {
		t.Error("nil quiet is active")
	}
}
