package clients

import (
	"context"
	"sync"
	"time"

	"github.com/mimecast/dtail/internal/clients/connectors"
)

const (
	maxConnectAttempts = 3
	maxConnectBackoff  = 8 * time.Second
)

// connectJob is one dial of a remote that may be re-queued after a transient
// failure so other servers are tried first.
type connectJob struct {
	index   int
	attempt int
	readyAt time.Time
	conn    connectors.Connector
}

// connectBacklog is a FIFO of dial jobs. Transient failures are pushed to the
// end with a readyAt in the future so workers keep connecting to other
// remotes meanwhile.
type connectBacklog struct {
	mu        sync.Mutex
	cond      *sync.Cond
	jobs      []connectJob
	remaining int
	done      bool
}

func newConnectBacklog(jobs []connectJob) *connectBacklog {
	b := &connectBacklog{jobs: jobs, remaining: len(jobs)}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *connectBacklog) push(job connectJob) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobs = append(b.jobs, job)
	b.cond.Broadcast()
}

// finish marks one remote as permanently done (success or final failure).
func (b *connectBacklog) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.remaining > 0 {
		b.remaining--
	}
	if b.remaining == 0 {
		b.done = true
	}
	b.cond.Broadcast()
}

// take returns the next job that is ready to dial. Jobs with a future readyAt
// stay on the backlog so workers can take other remotes first. ok is false
// when every remote is finished or ctx is done.
func (b *connectBacklog) take(ctx context.Context, now func() time.Time) (connectJob, bool) {
	for {
		if ctx.Err() != nil {
			return connectJob{}, false
		}

		b.mu.Lock()
		if b.done {
			b.mu.Unlock()
			return connectJob{}, false
		}

		nowT := now()
		readyIdx := -1
		var waitUntil time.Time
		for i, job := range b.jobs {
			if job.readyAt.After(nowT) {
				if waitUntil.IsZero() || job.readyAt.Before(waitUntil) {
					waitUntil = job.readyAt
				}
				continue
			}
			readyIdx = i
			break
		}
		if readyIdx >= 0 {
			job := b.jobs[readyIdx]
			b.jobs = append(b.jobs[:readyIdx], b.jobs[readyIdx+1:]...)
			b.mu.Unlock()
			return job, true
		}

		if len(b.jobs) == 0 {
			// Remotes are still in flight; wait for a re-queue or finish.
			if ctx.Err() != nil {
				b.mu.Unlock()
				return connectJob{}, false
			}
			stop := context.AfterFunc(ctx, func() { b.cond.Broadcast() })
			b.cond.Wait()
			stop()
			b.mu.Unlock()
			continue
		}

		delay := time.Until(waitUntil)
		b.mu.Unlock()
		if delay < 0 {
			delay = 0
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return connectJob{}, false
		case <-timer.C:
		}
	}
}

type lastDialErrorer interface {
	LastDialError() error
}

func transientDialFailure(conn connectors.Connector) bool {
	d, ok := conn.(lastDialErrorer)
	if !ok {
		return false
	}
	return connectors.IsTransientConnectError(d.LastDialError())
}

func connectRetryBackoff(failedAttempt int) time.Duration {
	delay := initialRetryDelay
	for i := 1; i < failedAttempt; i++ {
		next := delay * 2
		if next > maxConnectBackoff || next < delay {
			return maxConnectBackoff
		}
		delay = next
	}
	if delay > maxConnectBackoff {
		return maxConnectBackoff
	}
	return delay
}
