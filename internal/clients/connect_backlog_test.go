package clients

import (
	"context"
	"testing"
	"time"
)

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
