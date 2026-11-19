package sessionuser

import (
	"os/user"
	"testing"

	"github.com/mimecast/dtail/internal/io/fs"
	"github.com/mimecast/dtail/internal/logging"
)

// newTestUser creates a User with the given permission strings for testing.
// It bypasses PermissionLookup so the unit tests focus on iteratePaths and
// PathRules. The Name is the OS username of the test process: linuxacl builds
// call permissions.ToRead with that name (MayReadBeneath, ResolveReadTarget),
// and a fake name like "testuser" always fails under linuxacl CI.
func newTestUser(perms []string) *User {
	name := "testuser"
	if current, err := user.Current(); err == nil && current.Username != "" {
		name = current.Username
	}
	return &User{
		Name:          name,
		remoteAddress: "127.0.0.1",
		permissions:   perms,
		logger:        logging.NopLogger{},
	}
}

// TestIteratePaths_DenyWins verifies that a deny rule (prefix '!') wins over
// any subsequent allow rule for the same path. This is the canonical
// "deny-wins" / "first-matching-deny" semantics expected from an ACL system.
//
// Before the fix, the loop used last-match-wins semantics, so a trailing
// allow rule could silently neutralise an earlier deny — a security footgun.
func TestIteratePaths_DenyWins(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		permissions []string
		path        string
		permType    string
		wantPerm    bool
	}{
		{
			// Deny rule comes first; a later allow rule must NOT override it.
			name: "deny_then_allow_same_path_deny_wins",
			permissions: []string{
				"readfiles:!/var/log/secret.*",
				"readfiles:/var/log/.*",
			},
			path:     "/var/log/secret.log",
			permType: "readfiles",
			wantPerm: false,
		},
		{
			// Allow rule comes first, then a deny rule — deny must still win.
			name: "allow_then_deny_same_path_deny_wins",
			permissions: []string{
				"readfiles:/var/log/.*",
				"readfiles:!/var/log/secret.*",
			},
			path:     "/var/log/secret.log",
			permType: "readfiles",
			wantPerm: false,
		},
		{
			// A path that is only matched by the allow rule must be permitted.
			name: "allow_non_denied_path",
			permissions: []string{
				"readfiles:!/var/log/secret.*",
				"readfiles:/var/log/.*",
			},
			path:     "/var/log/app.log",
			permType: "readfiles",
			wantPerm: true,
		},
		{
			// Multiple deny rules — any matching deny must block the path.
			name: "multiple_denies_first_matches",
			permissions: []string{
				"readfiles:!/var/log/secret.*",
				"readfiles:!/var/log/private.*",
				"readfiles:/var/log/.*",
			},
			path:     "/var/log/private.log",
			permType: "readfiles",
			wantPerm: false,
		},
		{
			// Path not matched by any rule must not gain permission.
			name: "no_matching_rule_no_permission",
			permissions: []string{
				"readfiles:/var/log/.*",
			},
			path:     "/etc/passwd",
			permType: "readfiles",
			wantPerm: false,
		},
		{
			// Permission type mismatch: rule for a different type must not apply.
			name: "wrong_permission_type_ignored",
			permissions: []string{
				"writefiles:/var/log/.*",
			},
			path:     "/var/log/app.log",
			permType: "readfiles",
			wantPerm: false,
		},
	}

	for _, tc := range tests {
		tc := tc // capture range var for parallel sub-tests
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			u := newTestUser(tc.permissions)
			got, err := u.iteratePaths(tc.path, tc.permType, u.checkLog(false))
			if err != nil {
				t.Fatalf("iteratePaths returned unexpected error: %v", err)
			}
			if got != tc.wantPerm {
				t.Errorf("iteratePaths(%q, %q) = %v, want %v",
					tc.path, tc.permType, got, tc.wantPerm)
			}
		})
	}
}

// TestIteratePaths_InvalidRegex verifies that a malformed regex in the
// permission list is surfaced as an error rather than silently ignored.
func TestIteratePaths_InvalidRegex(t *testing.T) {
	t.Parallel()

	u := newTestUser([]string{"readfiles:[invalid"})
	_, err := u.iteratePaths("/var/log/app.log", "readfiles", u.checkLog(false))
	if err == nil {
		t.Error("expected an error for invalid regex, got nil")
	}
}

func TestValidateReadTarget_JournalUsesConfigPermissionOnly(t *testing.T) {
	t.Parallel()

	u := newTestUser([]string{`readfiles:^journal:(nginx|postgresql)\.service$`})
	target, ok := u.ValidateReadTarget("journal:nginx.service", "readfiles")
	if !ok {
		t.Fatal("expected journal target to pass config permission")
	}
	if target.Kind != fs.JournalKind {
		t.Fatalf("target.Kind = %v, want %v", target.Kind, fs.JournalKind)
	}
}

func TestValidateReadTarget_JournalDeniedByConfigPermission(t *testing.T) {
	t.Parallel()

	u := newTestUser([]string{`readfiles:^journal:(nginx|postgresql)\.service$`})
	_, ok := u.ValidateReadTarget("journal:ssh.service", "readfiles")
	if ok {
		t.Fatal("expected journal target to be denied by config permission")
	}
}

func TestValidateReadTarget_JournalDenyRuleWins(t *testing.T) {
	t.Parallel()

	u := newTestUser([]string{
		`readfiles:!^journal:postgresql\.service$`,
		`readfiles:^journal:.*\.service$`,
	})
	_, ok := u.ValidateReadTarget("journal:postgresql.service", "readfiles")
	if ok {
		t.Fatal("expected matching journal deny rule to block target")
	}
}

// TestValidateReadTarget_JournalDenyRuleNotBypassed checks targets that pass
// the readfiles rules as strings but make journalctl -u read the denied unit
// (a glob, the implicit .service suffix, a slice): they must be refused.
func TestValidateReadTarget_JournalDenyRuleNotBypassed(t *testing.T) {
	t.Parallel()

	tests := map[string][]string{
		`readfiles:^journal:.*\.service$`: {
			"journal:ssh*.service", "journal:ssh[d].service", "journal:*.service",
			"journal:ssh?.service",
		},
		`readfiles:^journal:.*`: {"journal:sshd", "journal:system.slice", "journal:sshd.servic*"},
	}
	for allow, specs := range tests {
		u := newTestUser([]string{`readfiles:!^journal:sshd\.service$`, allow})
		for _, spec := range specs {
			if _, ok := u.ValidateReadTarget(spec, "readfiles"); ok {
				t.Errorf("rules %q: %q passed, want refused", allow, spec)
			}
		}
		if _, ok := u.ValidateReadTarget("journal:nginx.service", "readfiles"); !ok {
			t.Errorf("rules %q: journal:nginx.service refused, want allowed", allow)
		}
	}
}
