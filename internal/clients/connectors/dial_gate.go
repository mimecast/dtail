package connectors

import (
	"context"
	"sync"
	"time"
)

// DialGate limits how many SSH dials may start at once. Acquire returns false
// when ctx is done before a slot is free. Release must be called once for
// every successful Acquire, including when the dial fails after Acquire.
type DialGate interface {
	Acquire(ctx context.Context) bool
	Release()
}

// ChannelDialGate adapts the historical buffered throttle channel.
type ChannelDialGate struct {
	Ch chan struct{}
}

// Acquire waits for a free slot on Ch or ctx cancellation.
func (g ChannelDialGate) Acquire(ctx context.Context) bool {
	if g.Ch == nil {
		return ctx.Err() == nil
	}
	select {
	case g.Ch <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// Release frees one slot on Ch.
func (g ChannelDialGate) Release() {
	if g.Ch == nil {
		return
	}
	<-g.Ch
}

const (
	// dialGateSuccessesPerUp is how many established sessions are needed
	// before the adaptive limit rises by one (slow upthrottle).
	dialGateSuccessesPerUp = 8
)

// AdaptiveDialGate caps concurrent dials at a movable limit between Floor
// and Ceiling. Transient failures call Down (fast: halves the limit);
// established sessions call Up (slow: +1 after dialGateSuccessesPerUp
// successes).
type AdaptiveDialGate struct {
	mu             sync.Mutex
	active         int
	limit          int
	ceiling        int
	floor          int
	successes      int
	successesPerUp int
	waiters        []chan struct{}
}

// NewAdaptiveDialGate returns a gate whose initial and maximum concurrency
// is ceiling. floor is the lowest limit Down may reach (at least 1).
func NewAdaptiveDialGate(ceiling, floor int) *AdaptiveDialGate {
	if ceiling < 1 {
		ceiling = 1
	}
	if floor < 1 {
		floor = 1
	}
	if floor > ceiling {
		floor = ceiling
	}
	return &AdaptiveDialGate{
		limit:          ceiling,
		ceiling:        ceiling,
		floor:          floor,
		successesPerUp: dialGateSuccessesPerUp,
	}
}

// Acquire waits until active < limit or ctx is done.
func (g *AdaptiveDialGate) Acquire(ctx context.Context) bool {
	for {
		g.mu.Lock()
		if g.active < g.limit {
			g.active++
			g.mu.Unlock()
			return true
		}
		wait := make(chan struct{})
		g.waiters = append(g.waiters, wait)
		g.mu.Unlock()

		select {
		case <-ctx.Done():
			g.mu.Lock()
			g.removeWaiter(wait)
			g.mu.Unlock()
			return false
		case <-wait:
			// retry the limit check
		}
	}
}

// Release frees one active dial slot and wakes a waiter if any.
func (g *AdaptiveDialGate) Release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active > 0 {
		g.active--
	}
	g.signalOneLocked()
}

// Down quickly halves the current limit (not below floor) and clears the
// slow-up success streak. Safe under concurrent dials: active may briefly
// exceed limit until those dials Release.
func (g *AdaptiveDialGate) Down() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.successes = 0
	next := g.limit / 2
	if next < g.floor {
		next = g.floor
	}
	g.limit = next
	// Do not wake waiters: they must wait until active falls under the new limit.
}

// Up slowly raises the limit toward ceiling: one step after successesPerUp
// established connections since the last Down or Up step.
func (g *AdaptiveDialGate) Up() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limit >= g.ceiling {
		g.successes = 0
		return
	}
	g.successes++
	if g.successes < g.successesPerUp {
		return
	}
	g.successes = 0
	g.limit++
	g.signalOneLocked()
}

// Limit returns the current concurrency limit (for tests and stats).
func (g *AdaptiveDialGate) Limit() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.limit
}

func (g *AdaptiveDialGate) signalOneLocked() {
	if len(g.waiters) == 0 {
		return
	}
	w := g.waiters[0]
	g.waiters = g.waiters[1:]
	close(w)
}

func (g *AdaptiveDialGate) removeWaiter(wait chan struct{}) {
	for i, w := range g.waiters {
		if w == wait {
			g.waiters = append(g.waiters[:i], g.waiters[i+1:]...)
			return
		}
	}
}

// ConnectRetry configures how ServerConnection retries transient dial and
// handshake failures before reporting them.
type ConnectRetry struct {
	// MaxAttempts is the number of dial attempts (default 3 when zero for
	// the adaptive path; set to 1 to disable retries).
	MaxAttempts int
	// Sleep waits delay or returns false when ctx is done.
	Sleep func(ctx context.Context, delay time.Duration) bool
	// OnTransient is called after a transient failure before the backoff
	// sleep (typically AdaptiveDialGate.Down).
	OnTransient func()
	// OnEstablished is called once the SSH session is up (typically
	// AdaptiveDialGate.Up).
	OnEstablished func()
	// InitialBackoff is the first retry delay (default 2s).
	InitialBackoff time.Duration
}

func (r ConnectRetry) maxAttempts() int {
	if r.MaxAttempts > 0 {
		return r.MaxAttempts
	}
	return 3
}

func (r ConnectRetry) initialBackoff() time.Duration {
	if r.InitialBackoff > 0 {
		return r.InitialBackoff
	}
	return 2 * time.Second
}
