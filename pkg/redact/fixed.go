package redact

import "regexp"

// fixedRules returns the fixed-format secret rules in priority order (research R4, R5).
// Every rule takes group 1 of its pattern as the secret. Boundary groups around
// group 1 are context and stay in the text.
func fixedRules() []Rule {
	specs := []struct{ name, pattern string }{
		// Multi-line block. Lazy: a truncated block runs to the end of the text.
		{"private_key", `(?s)(-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z))`},
		{"jwt", `(?:^|[^A-Za-z0-9_-])(eyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)`},
		// anthropic_key goes before openai_key: sk-ant-... also matches the OpenAI shape.
		{"anthropic_key", `(?:^|[^A-Za-z0-9_-])(sk-ant-[A-Za-z0-9_-]{20,})`},
		{"openai_key", `(?:^|[^A-Za-z0-9_-])(sk-(?:proj-)?[A-Za-z0-9_-]{20,})`},
		{"github_token", `(?:^|[^A-Za-z0-9_])(gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,})`},
		{"gitlab_token", `(?:^|[^A-Za-z0-9_-])(glpat-[A-Za-z0-9_-]{20,})`},
		// Exact length; the trailing boundary is outside group 1.
		{"aws_key", `(?:^|[^A-Za-z0-9])(AKIA[0-9A-Z]{16})(?:[^A-Za-z0-9]|$)`},
		{"telegram_token", `(?:^|[^0-9])([0-9]{8,10}:[A-Za-z0-9_-]{35})(?:[^A-Za-z0-9_-]|$)`},
	}
	rules := make([]Rule, 0, len(specs))
	for _, s := range specs {
		rules = append(rules, RegexpRule(s.name, regexp.MustCompile(s.pattern), 1))
	}
	return rules
}
