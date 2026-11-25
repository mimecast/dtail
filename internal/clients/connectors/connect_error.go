package connectors

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
)

// IsTransientConnectError reports whether err is a connect/handshake failure
// that is worth retrying after a short backoff (EOF mid-handshake, dial
// timeout, connection reset), as opposed to a permanent failure such as
// authentication or a changed host key.
func IsTransientConnectError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, ErrJournalUnsupported) {
		return false
	}

	lower := strings.ToLower(err.Error())

	// Permanent: auth and host-key decisions must not be retried in a loop.
	permanent := []string{
		"unable to authenticate",
		"no supported methods remain",
		"permission denied",
		"host key changed",
		"key is unknown",
		"knownhosts:",
		"agent: failed to sign challenge",
	}
	for _, p := range permanent {
		if strings.Contains(lower, p) {
			return false
		}
	}

	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}

	transient := []string{
		"ssh handshake failed",
		"no handshake within",
		"failed to dial tcp",
		"connection reset",
		"connection refused",
		"broken pipe",
		"i/o timeout",
		"eof",
	}
	for _, t := range transient {
		if strings.Contains(lower, t) {
			return true
		}
	}
	return false
}
