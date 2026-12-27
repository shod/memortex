package gitrepo

import (
	"strings"
)

// NormalizeOrigin turns a remote url into the form "host/path" in lower case.
// ok is false for a local path or an url that has no host.
//
// The user part (everything up to the last "@" of the authority) is removed
// first, so a token or a password never reaches the result.
//
// @created-by T007
// @modified-by T008
// @spec FR-010
func NormalizeOrigin(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsRune(s, '\\') || strings.HasPrefix(s, "/") {
		return "", false
	}

	scheme, rest, hasScheme := strings.Cut(s, "://")
	if hasScheme {
		switch strings.ToLower(scheme) {
		case "https", "http", "ssh", "git":
		default:
			return "", false
		}
	} else {
		rest = s
	}

	rest = stripUser(rest)

	var host, path string
	if hasScheme {
		host, path, _ = strings.Cut(rest, "/")
		host = stripPort(host)
	} else {
		// scp style: host:path. A single letter host is a Windows drive.
		var found bool
		host, path, found = strings.Cut(rest, ":")
		if !found || len(host) < 2 {
			return "", false
		}
	}
	if host == "" || strings.ContainsAny(host, "/ ") {
		return "", false
	}

	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	path = strings.Trim(path, "/")
	segments := strings.Split(path, "/")
	if len(segments) < 2 {
		return "", false
	}
	for _, seg := range segments {
		if seg == "" {
			return "", false
		}
	}
	return strings.ToLower(host + "/" + path), true
}

// stripUser removes "user@" or "user:secret@" from the start of s. The
// authority ends at the first "/".
func stripUser(s string) string {
	authority, _, _ := strings.Cut(s, "/")
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		return s[at+1:]
	}
	return s
}

// stripPort removes a trailing ":digits" from host.
func stripPort(host string) string {
	i := strings.LastIndexByte(host, ':')
	if i < 0 || i == len(host)-1 {
		return host
	}
	for _, c := range host[i+1:] {
		if c < '0' || c > '9' {
			return host
		}
	}
	return host[:i]
}
