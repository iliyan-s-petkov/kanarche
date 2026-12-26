package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"kanarche.eu/internal/i18n"
	"kanarche.eu/internal/push"
	"kanarche.eu/internal/store"
)

type Store interface {
	ListAlerts(ctx context.Context) ([]store.AlertSub, error)
	AlertReadings(ctx context.Context, sensorIDs []int64) (map[int64]map[string]store.AlertReading, error)
	SaveAlertState(ctx context.Context, endpoint string, updatedAt time.Time, state []byte) error
	DeleteAlert(ctx context.Context, endpoint string) error
}

type Pusher interface {
	Send(ctx context.Context, sub push.Subscription, m push.Message) error
}

const (
	runTimeout   = 4 * time.Minute
	writeTimeout = 10 * time.Second
	parallel     = 8
)

type Runner struct {
	store  Store
	pusher Pusher
	cat    *i18n.Catalogue
	// maxGap is the silence after which earlier readings no longer count towards a streak.
	maxGap time.Duration
	now    func() time.Time
	poke   chan struct{}
}

func NewRunner(s Store, p Pusher, cat *i18n.Catalogue, maxGap time.Duration) *Runner {
	return &Runner{store: s, pusher: p, cat: cat, maxGap: maxGap, now: time.Now, poke: make(chan struct{}, 1)}
}

// Notify asks for a run and returns at once; a pending request absorbs the next one.
func (r *Runner) Notify() {
	select {
	case r.poke <- struct{}{}:
	default:
	}
}

// Loop runs once per Notify until ctx is cancelled.
func (r *Runner) Loop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.poke:
		}
		runCtx, cancel := context.WithTimeout(ctx, runTimeout)
		if err := r.Run(runCtx); err != nil {
			slog.Error("alert run failed", "error", err)
		}
		cancel()
	}
}

// Run evaluates every subscription against the newest readings.
func (r *Runner) Run(ctx context.Context) error {
	subs, err := r.store.ListAlerts(ctx)
	if err != nil || len(subs) == 0 {
		return err
	}
	ids := make([]int64, 0, len(subs))
	for _, s := range subs {
		ids = append(ids, s.SensorID)
	}
	slices.Sort(ids)
	readings, err := r.store.AlertReadings(ctx, slices.Compact(ids))
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, parallel)
	for _, s := range subs {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			r.one(ctx, s, readings[s.SensorID])
		})
	}
	return nil
}

type metricState struct {
	At   time.Time `json:"at"`
	High SideState `json:"high"`
	Low  SideState `json:"low"`
}

func (r *Runner) one(ctx context.Context, s store.AlertSub, readings map[string]store.AlertReading) {
	state := map[string]metricState{}
	if err := json.Unmarshal(s.State, &state); err != nil {
		slog.Warn("alert state unreadable, starting over", "error", err)
		state = map[string]metricState{}
	}
	before, _ := json.Marshal(state)

	var quiet *Quiet
	if s.QuietFrom != nil && s.QuietTo != nil {
		quiet = &Quiet{From: *s.QuietFrom, To: *s.QuietTo}
	}
	isQuiet := quiet.Active(r.now())

	for metric, limit := range s.Limits {
		got, ok := readings[metric]
		if !ok {
			continue
		}
		ms := state[metric]
		isNew := got.At.After(ms.At)
		if isNew && got.At.Sub(ms.At) > r.maxGap {
			ms.High.Streak, ms.Low.Streak = 0, 0
		}
		need := 2
		if got.Source == store.HeadlineOfficial {
			need = 1
		}
		reading := Reading{Value: got.Value, At: got.At}
		for _, side := range []struct {
			name  Side
			limit *int
			state *SideState
		}{{High, limit.High, &ms.High}, {Low, limit.Low, &ms.Low}} {
			if side.limit == nil {
				continue
			}
			next, send := Step(side.name, *side.limit, need, *side.state, reading, isNew, isQuiet)
			*side.state = next
			if !send {
				continue
			}
			m := limitMessage(r.cat, s.Lang, s.SensorID, s.Station, metric, side.name, *side.limit, reading)
			err := r.pusher.Send(ctx, push.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, m)
			switch {
			case err == nil:
				side.state.Pending = false
			case errors.Is(err, push.ErrGone):
				wctx, cancel := writeContext(ctx)
				defer cancel()
				if err := r.store.DeleteAlert(wctx, s.Endpoint); err != nil {
					slog.Error("alert delete failed", "error", err)
				}
				return
			default:
				// Push errors name the host and status only. Pending stays for the next run.
				slog.Warn("alert push failed", "error", err)
			}
		}
		if isNew {
			ms.At = got.At
		}
		state[metric] = ms
	}

	after, err := json.Marshal(state)
	if err != nil || bytes.Equal(before, after) {
		return
	}
	wctx, cancel := writeContext(ctx)
	defer cancel()
	if err := r.store.SaveAlertState(wctx, s.Endpoint, s.UpdatedAt, after); err != nil {
		slog.Error("alert state save failed", "error", err)
	}
}

// writeContext outlives a cancelled run, so a sent alert is still recorded and not sent twice.
func writeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
}
