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

// connectAttemptFunc runs one dial of job and, if it came up, its whole
// session. It calls sessionUp (at most once matters) as soon as the session
// is established, before the session ends. It returns the status of the
// attempt and, for a transient dial failure that is to be tried again, the
// job to put back on the backlog (nil when the remote is done).
type connectAttemptFunc func(job connectJob, sessionUp func()) (status int, requeue *connectJob)

// runConnectPool works the backlog off with a pool of workers that grows
// dynamically. It starts dialers workers (at least one, at most the number
// of remotes). A worker whose session comes up starts a replacement worker
// right away and leaves the pool once that session ended, so dialers bounds
// only the remotes being dialled, never the sessions: every remote of the
// backlog gets its session, however small dialers is. A worker whose dial
// failed (no session) stays and takes the next job. It returns the highest
// status of all attempts once every remote is done or ctx ended.
func runConnectPool(ctx context.Context, backlog *connectBacklog, now func() time.Time,
	dialers int, attempt connectAttemptFunc) (status int) {

	backlog.mu.Lock()
	remotes := backlog.remaining
	backlog.mu.Unlock()
	if dialers < 1 {
		dialers = 1
	}
	if dialers > remotes {
		dialers = remotes
	}

	var wg sync.WaitGroup
	var mutex sync.Mutex
	var worker func()
	// spawn is only called before wg.Wait returns: by the loop below or by
	// a running worker, whose own wg.Done is still pending.
	spawn := func() {
		wg.Add(1)
		go worker()
	}
	worker = func() {
		defer wg.Done()
		for {
			job, ok := backlog.take(ctx, now)
			if !ok {
				return
			}
			var handedOff sync.Once
			up := false
			connStatus, requeue := attempt(job, func() {
				handedOff.Do(func() {
					up = true
					spawn()
				})
			})
			// The session of job ended, so sessionUp can not run anymore and
			// reading up without a lock is safe (handedOff.Do synchronises).
			handedOff.Do(func() {})

			if requeue != nil {
				backlog.push(*requeue)
			} else {
				mutex.Lock()
				if connStatus > status {
					status = connStatus
				}
				mutex.Unlock()
				backlog.finish()
			}
			if up {
				// The replacement spawned at session up dials for us now.
				return
			}
		}
	}
	for range dialers {
		spawn()
	}
	wg.Wait()
	return status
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
