package connectors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func TestIsTransientConnectError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "canceled", err: context.Canceled, want: false},
		{name: "auth", err: errors.New("SSH handshake failed: unable to authenticate"), want: false},
		{name: "no methods", err: errors.New("ssh: handshake failed: ssh: unable to authenticate, attempted methods [none publickey], no supported methods remain"), want: false},
		{name: "host key unknown", err: errors.New("knownhosts: key is unknown"), want: false},
		{name: "yubikey", err: errors.New("agent: failed to sign challenge"), want: false},
		{name: "eof wrapped", err: fmt.Errorf("SSH handshake failed for h: %w", io.EOF), want: true},
		{name: "handshake eof string", err: errors.New("SSH handshake failed for h: EOF"), want: true},
		{name: "no handshake within", err: errors.New("SSH handshake failed for h: no handshake within 30s: i/o timeout"), want: true},
		{name: "dial timeout", err: errors.New("failed to dial TCP connection to h: dial tcp: i/o timeout"), want: true},
		{name: "connection reset", err: errors.New("failed to dial TCP connection to h: connection reset by peer"), want: true},
		{name: "connection refused", err: errors.New("failed to dial TCP connection to h: connect: connection refused"), want: true},
		{name: "net timeout", err: &net.DNSError{Err: "timeout", IsTimeout: true}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTransientConnectError(tt.err); got != tt.want {
				t.Fatalf("IsTransientConnectError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestAdaptiveDialGateDownFastUpSlow(t *testing.T) {
	g := NewAdaptiveDialGate(16, 2)
	if g.Limit() != 16 {
		t.Fatalf("initial limit = %d, want 16", g.Limit())
	}
	g.Down()
	if g.Limit() != 8 {
		t.Fatalf("after Down limit = %d, want 8", g.Limit())
	}
	g.Down()
	if g.Limit() != 4 {
		t.Fatalf("after second Down limit = %d, want 4", g.Limit())
	}
	g.Down()
	if g.Limit() != 2 {
		t.Fatalf("after third Down limit = %d, want floor 2", g.Limit())
	}
	g.Down()
	if g.Limit() != 2 {
		t.Fatalf("Down at floor limit = %d, want 2", g.Limit())
	}

	for i := 0; i < dialGateSuccessesPerUp-1; i++ {
		g.Up()
		if g.Limit() != 2 {
			t.Fatalf("Up before streak complete raised limit to %d", g.Limit())
		}
	}
	g.Up()
	if g.Limit() != 3 {
		t.Fatalf("after %d Ups limit = %d, want 3", dialGateSuccessesPerUp, g.Limit())
	}
}

func TestAdaptiveDialGateAcquireRespectsLimit(t *testing.T) {
	g := NewAdaptiveDialGate(2, 1)
	ctx := context.Background()
	if !g.Acquire(ctx) || !g.Acquire(ctx) {
		t.Fatal("expected two acquires at limit 2")
	}
	ctxShort, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if g.Acquire(ctxShort) {
		t.Fatal("third acquire should block until timeout")
	}
	g.Release()
	if !g.Acquire(ctx) {
		t.Fatal("acquire after release failed")
	}
}

func TestAdaptiveDialGateDownResetsUpStreak(t *testing.T) {
	g := NewAdaptiveDialGate(8, 2)
	g.Down() // 4
	for i := 0; i < dialGateSuccessesPerUp-1; i++ {
		g.Up()
	}
	g.Down() // back toward floor, streak cleared
	if g.Limit() != 2 {
		t.Fatalf("limit after Down = %d, want 2", g.Limit())
	}
	g.Up()
	if g.Limit() != 2 {
		t.Fatalf("single Up after Down should not raise yet, limit=%d", g.Limit())
	}
}
