package git

import (
	"regexp"
	"strings"
)

// RemoteURL is the authority-bearing part of a Git remote URL. Only the
// transport, user, host, and port are modeled: owner and repository names say
// nothing about authentication and are deliberately not interpreted.
type RemoteURL struct {
	Transport string
	User      string
	Host      string
	Port      string
}

var (
	urlSchemePattern = regexp.MustCompile(`^([^:/]+)://(?:([^/@]*)@)?([^/:?#]+)(?::([^/?#]*))?(?:[/?#]|$)`)
	urlSCPPattern    = regexp.MustCompile(`^(?:([^@/:]+)@)?([^/:]+):[^:]`)
	// HTTP(S)/FTP userinfo (token or user:password) before the host.
	redactHTTPPattern = regexp.MustCompile(`(?i)^((?:https?|ftp)://)[^/@]+@`)
	// Any other scheme with user:password userinfo.
	redactOtherPattern = regexp.MustCompile(`^([^:/]+://)[^/@]*:[^/@]*@`)
)

// ParseRemoteURL extracts the transport authority from a Git remote URL in
// either scheme (ssh://, https://) or scp-like (git@host:path) form. It reports
// false when neither form matches.
func ParseRemoteURL(raw string) (RemoteURL, bool) {
	if m := urlSchemePattern.FindStringSubmatch(raw); m != nil {
		return RemoteURL{Transport: m[1], User: m[2], Host: m[3], Port: m[4]}, true
	}
	if m := urlSCPPattern.FindStringSubmatch(raw); m != nil {
		return RemoteURL{User: m[1], Host: m[2]}, true
	}
	return RemoteURL{}, false
}

// RedactURL removes embedded credentials from a remote URL for display.
// Tokens and passwords are replaced with [redacted]; the scheme and host stay
// readable. URLs without userinfo are returned unchanged.
func RedactURL(raw string) string {
	if redactHTTPPattern.MatchString(raw) {
		return redactHTTPPattern.ReplaceAllString(raw, "${1}[redacted]@")
	}
	if m := redactOtherPattern.FindStringSubmatch(raw); m != nil {
		return m[1] + "[redacted]@" + strings.TrimPrefix(raw, m[0])
	}
	return raw
}
