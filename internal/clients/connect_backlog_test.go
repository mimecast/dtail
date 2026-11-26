package clients

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func poolJobs(n int) *connectBacklog {
	jobs := make([]connectJob, n)
	for i := range jobs {
		jobs[i] = connectJob{index: i, attempt: 1}
	}
	return newConnectBacklog(jobs)
}

// TestConnectPoolSessionsExceedDialers: with 2 dialers, all 50 remotes must
// hold their session at the same time. The old fixed pool capped the
// sessions at the number of dialers (20 on a 2-core client with --cpc 10).
func TestConnectPoolSessionsExceedDialers(t *testing.T) {
	const remotes, dialers = 50, 2
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var dialing, maxDialing, inSession atomic.Int64
	allUp := make(chan struct{})
	var allUpOnce sync.Once

	status := runConnectPool(ctx, poolJobs(remotes), time.Now, dialers,
		func(job connectJob, sessionUp func()) (int, *connectJob) {
			d := dialing.Add(1)
			for {
				m := maxDialing.Load()
				if d <= m || maxDialing.CompareAndSwap(m, d) {
					break
				}
			}
			time.Sleep(time.Millisecond) // the dial
			dialing.Add(-1)
			sessionUp()
			if inSession.Add(1) == remotes {
				allUpOnce.Do(func() { close(allUp) })
			}
			// The session lasts until every remote has its session.
			select {
			case <-allUp:
			case <-ctx.Done():
				t.Errorf("only %d of %d sessions came up concurrently", inSession.Load(), remotes)
			}
			return job.index % 3, nil
		})

	if got := inSession.Load(); got != remotes {
		t.Fatalf("sessions = %d, want %d", got, remotes)
	}
	if got := maxDialing.Load(); got > dialers {
		t.Fatalf("concurrent dials = %d, want at most %d", got, dialers)
	}
	if status != 2 {
		t.Fatalf("status = %d, want highest attempt status 2", status)
	}
}

// TestConnectPoolFailedDialKeepsWorker: dials that never bring a session up
// (no sessionUp) keep their worker, which takes the next remote, and a
// re-queued job is dialled again.
func TestConnectPoolFailedDialKeepsWorker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var mu sync.Mutex
	attempts := map[int]int{}
	status := runConnectPool(ctx, poolJobs(10), time.Now, 1,
		func(job connectJob, _ func()) (int, *connectJob) {
			mu.Lock()
			attempts[job.index]++
			mu.Unlock()
			if job.index == 4 && job.attempt == 1 {
				return 0, &connectJob{index: job.index, attempt: 2, conn: job.conn}
			}
			return 1, nil
		})

	if ctx.Err() != nil {
		t.Fatal("pool did not finish")
	}
	if status != 1 {
		t.Fatalf("status = %d, want 1", status)
	}
	for i := range 10 {
		want := 1
		if i == 4 {
			want = 2
		}
		if attempts[i] != want {
			t.Fatalf("attempts[%d] = %d, want %d", i, attempts[i], want)
		}
	}
}

func TestConnectBacklogPrefersReadyOverDeferred(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	clock := now
	b := newConnectBacklog([]connectJob{
		{index: 0, attempt: 2, readyAt: now.Add(time.Hour)},
		{index: 1, attempt: 1},
		{index: 2, attempt: 1},
	})

	job, ok := b.take(context.Background(), func() time.Time { return clock })
	if !ok || job.index != 1 {
		t.Fatalf("first take = %+v ok=%v, want index 1", job, ok)
	}
	job, ok = b.take(context.Background(), func() time.Time { return clock })
	if !ok || job.index != 2 {
		t.Fatalf("second take = %+v ok=%v, want index 2", job, ok)
	}

	b.push(connectJob{index: 3, attempt: 1})
	job, ok = b.take(context.Background(), func() time.Time { return clock })
	if !ok || job.index != 3 {
		t.Fatalf("third take = %+v ok=%v, want newly pushed index 3 before deferred 0", job, ok)
	}

	clock = now.Add(time.Hour + time.Second)
	job, ok = b.take(context.Background(), func() time.Time { return clock })
	if !ok || job.index != 0 {
		t.Fatalf("fourth take = %+v ok=%v, want deferred index 0 once ready", job, ok)
	}
}

func TestConnectBacklogFinishStopsTakers(t *testing.T) {
	b := newConnectBacklog([]connectJob{{index: 0, attempt: 1}})
	job, ok := b.take(context.Background(), time.Now)
	if !ok || job.index != 0 {
		t.Fatalf("take = %+v ok=%v", job, ok)
	}
	b.finish()
	job, ok = b.take(context.Background(), time.Now)
	if ok {
		t.Fatalf("take after finish returned job %+v", job)
	}
}

func TestConnectRetryBackoff(t *testing.T) {
	if got := connectRetryBackoff(1); got != initialRetryDelay {
		t.Fatalf("backoff after attempt 1 = %v, want %v", got, initialRetryDelay)
	}
	if got := connectRetryBackoff(2); got != 4*time.Second {
		t.Fatalf("backoff after attempt 2 = %v, want 4s", got)
	}
	if got := connectRetryBackoff(3); got != maxConnectBackoff {
		t.Fatalf("backoff after attempt 3 = %v, want %v", got, maxConnectBackoff)
	}
}
