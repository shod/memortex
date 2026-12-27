// Package redact masks secrets in collected text.
//
// Every secret found in the input is replaced with the marker
// [REDACTED:<name>]. The <name> part matches ^[a-z0-9_]+$ and names the
// secret type (for example a token, a key or a password).
//
// The package does no I/O, no network calls and no logging. It is safe for
// concurrent use: a Redactor is immutable after it is built.
//
// The public API and its behavior contract are in
// specs/003-secret-redaction/contracts/redact-api.md. The collector rules
// that use this package are in docs/design/spec-collector-claude-code.md
// section 9.
//
// # Add a secret type
//
// To add a new secret type, do these steps:
//
//  1. Write the cases file with register. Give the type at least 3 positive
//     and 3 negative cases. The meta test TestTypeCoverage fails when a type
//     has fewer than 3 positive or 3 negative cases. Build each test secret
//     at run time, from parts or with token(...). Do not write the secret as
//     one literal: the secret scanner rejects it.
//  2. Add the rule to builtinRules() at the right priority. The order of the
//     list is the priority. Put a fixed-format rule before the generic rules.
//  3. Use RegexpRule. Use a custom Find only for checks after the match.
//  4. Run the tests: mise exec -- go test ./pkg/redact/
//
// Callers do not change. redact.Redact and redact.Default() use the new
// rule without any edit.
package redact
