package redact

import "regexp"

// dbURLRe matches "scheme://user:password@host" for any scheme (research R7).
// Group 1 is the password. It is greedy and may contain @, so it runs to the last @
// before the host. An empty password does not match. The host starts with a letter,
// a digit or [ (IPv6).
var dbURLRe = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9+.-])[a-z][a-z0-9+.-]*://[^\s:/?#@]+:([^\s/?#]+)@[A-Za-z0-9\[]`)

// dbURLRule returns the db_url rule. The count goes to db_url (FR-006),
// but the text gets the password marker.
func dbURLRule() Rule {
	rule := RegexpRule("db_url", dbURLRe, 1)
	rule.Marker = "password"
	return rule
}
