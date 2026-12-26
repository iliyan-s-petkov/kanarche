// Package alert decides when a sensor reading becomes a push message and sends it.
package alert

import "time"

type Side string

const (
	High Side = "high"
	Low  Side = "low"
)

type SideState struct {
	Known   bool `json:"known,omitempty"`
	Armed   bool `json:"armed,omitempty"`
	Pending bool `json:"pending,omitempty"`
	Streak  int  `json:"streak,omitempty"`
}

type Reading struct {
	Value float64
	At    time.Time
}

// Step advances one limit by one reading and reports whether to send. The caller clears Pending after a successful send.
func Step(side Side, limit, need int, st SideState, r Reading, isNew, quiet bool) (SideState, bool) {
	past := r.Value > float64(limit)
	// Times ten, so the 10% margin stays exact for whole limits.
	rearm := r.Value*10 <= float64(limit*9)
	if side == Low {
		past = r.Value < float64(limit)
		rearm = r.Value*10 >= float64(limit*11)
	}
	switch {
	case !isNew:
	case !st.Known:
		st = SideState{Known: true, Armed: !past}
	case st.Armed:
		if !past {
			st.Streak = 0
		} else if st.Streak++; st.Streak >= need {
			st = SideState{Known: true, Pending: true}
		}
	case rearm:
		st = SideState{Known: true, Armed: true}
	}
	if !st.Pending || quiet {
		return st, false
	}
	st.Pending = past
	return st, past
}

// Quiet is a daily window in minutes after midnight, Europe/Sofia.
type Quiet struct{ From, To int }

var sofia = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Sofia")
	if err != nil {
		panic(err) // cmd/airbg embeds tzdata
	}
	return loc
}()

// Active reports whether t falls in the window. From > To spans midnight.
func (q *Quiet) Active(t time.Time) bool {
	if q == nil {
		return false
	}
	t = t.In(sofia)
	m := t.Hour()*60 + t.Minute()
	if q.From <= q.To {
		return m >= q.From && m < q.To
	}
	return m >= q.From || m < q.To
}
