package gid

import (
	"strings"
	"testing"
)

func TestCheckIdentityMismatch(t *testing.T) {
	dir := gidFixture(t)
	t.Setenv("GIT_AUTHOR_NAME", "Override")
	code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, "tester", true), "check")
	if code != 1 {
		t.Errorf("exit = %d, want 1\n%s", code, out)
	}
	for _, want := range []string{
		"FAIL  Author",
		"Resolved identity differs from configuration",
		"Expected", "Test User <test@example.com>",
		"Actual", "Override <test@example.com>",
		"PASS  Committer",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestSigningCheck(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(t *testing.T, dir string)
		wantCode int
		want     string
	}{
		{
			name: "valid", mutate: func(*testing.T, string) {},
			wantCode: 0, want: "SSH signing configured",
		},
		{
			name: "wrong format",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "gpg.format", "openpgp")
			},
			wantCode: 1, want: "Expected gpg.format=ssh; actual: openpgp.",
		},
		{
			name: "signing disabled",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "commit.gpgsign", "false")
			},
			wantCode: 1, want: "Expected commit.gpgSign=true; actual: false.",
		},
		{
			name: "invalid boolean",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "commit.gpgsign", "maybe")
			},
			wantCode: 1, want: "Expected commit.gpgSign=true; actual: invalid.",
		},
		{
			name: "missing key file",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "user.signingKey", "~/.ssh/missing.pub")
			},
			wantCode: 1, want: "Signing key file is missing or unreadable: ~/.ssh/missing.pub",
		},
		{
			name: "inline key",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "user.signingKey", "key::ssh-ed25519 AAAA")
			},
			wantCode: 0, want: "SSH signing configured",
		},
		{
			name: "key command",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "--unset", "user.signingKey")
				gitIn(t, dir, "config", "gpg.ssh.defaultKeyCommand", "ssh-keygen -Y sign")
			},
			wantCode: 3, want: "Signing key is selected by command",
		},
		{
			name: "no key at all",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "config", "--unset", "user.signingKey")
			},
			wantCode: 1, want: "No SSH signing key is configured.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gidFixture(t)
			tc.mutate(t, dir)
			s, buf := testSession(t, dir)
			if code := s.signingCheck(); code != tc.wantCode {
				t.Errorf("signingCheck = %d, want %d\n%s", code, tc.wantCode, buf.String())
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Errorf("output missing %q:\n%s", tc.want, buf.String())
			}
		})
	}
}

func TestCheckAggregation(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(t *testing.T, dir string)
		probes   probes
		wantCode int
		want     string
	}{
		{
			name: "all pass", mutate: func(*testing.T, string) {},
			probes:   fakeProbes(successBanner, 1, "tester", true),
			wantCode: 0, want: "6 passed · 0 warnings · 0 failed",
		},
		{
			name: "warning does not fail",
			mutate: func(t *testing.T, dir string) {
				gitIn(t, dir, "remote", "remove", "origin")
			},
			probes:   fakeProbes(successBanner, 1, "tester", true),
			wantCode: 0, want: "5 passed · 1 warning · 0 failed",
		},
		{
			name:     "failure fails",
			mutate:   func(*testing.T, string) {},
			probes:   fakeProbes("", 255, "tester", true),
			wantCode: 1, want: "5 passed · 0 warnings · 1 failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gidFixture(t)
			tc.mutate(t, dir)
			code, out := runGidProbes(t, dir, tc.probes, "check")
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d\n%s", code, tc.wantCode, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output missing %q:\n%s", tc.want, out)
			}
			if !strings.Contains(out, "Operational signing not tested.") {
				t.Errorf("output missing signing caveat:\n%s", out)
			}
		})
	}
}
