package git

import "testing"

func TestParseRemoteURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want RemoteURL
		ok   bool
	}{
		{"scp with user", "git@github.com:owner/repo.git", RemoteURL{User: "git", Host: "github.com"}, true},
		{"scp without user", "github.com:owner/repo.git", RemoteURL{Host: "github.com"}, true},
		{"ssh scheme", "ssh://git@github.com:22/owner/repo.git", RemoteURL{Transport: "ssh", User: "git", Host: "github.com", Port: "22"}, true},
		{"https", "https://github.com/owner/repo.git", RemoteURL{Transport: "https", Host: "github.com"}, true},
		{"https with token", "https://token@github.com/owner/repo.git", RemoteURL{Transport: "https", User: "token", Host: "github.com"}, true},
		{"file scheme falls back to scp-like", "file:///tmp/repo", RemoteURL{Host: "file"}, true},
		{"empty", "", RemoteURL{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseRemoteURL(tc.raw)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if got != tc.want {
				t.Errorf("ParseRemoteURL(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func FuzzParseRemoteURL(f *testing.F) {
	for _, seed := range []string{
		"git@github.com:owner/repo.git",
		"ssh://git@github.com:22/owner/repo.git",
		"https://user:pass@github.com/owner/repo.git",
		"file:///tmp/repo",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		_, _ = ParseRemoteURL(raw)
	})
}

func FuzzRedactURL(f *testing.F) {
	for _, seed := range []string{
		"https://token@github.com/owner/repo.git",
		"ssh://user:pass@example.com/r",
		"git@github.com:owner/repo.git",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		_ = RedactURL(raw)
	})
}

func TestRedactURL(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"https://user:secret@github.com/o/r.git", "https://[redacted]@github.com/o/r.git"},
		{"https://token@github.com/o/r.git", "https://[redacted]@github.com/o/r.git"},
		{"http://user:secret@example.com/r", "http://[redacted]@example.com/r"},
		{"ftp://user:secret@example.com/r", "ftp://[redacted]@example.com/r"},
		{"ssh://user:secret@example.com/r", "ssh://[redacted]@example.com/r"},
		{"git@github.com:o/r.git", "git@github.com:o/r.git"},
		{"https://github.com/o/r.git", "https://github.com/o/r.git"},
		{"https://github.com/o/r@2.git", "https://github.com/o/r@2.git"},
	}
	for _, tc := range cases {
		if got := RedactURL(tc.raw); got != tc.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
