package logging

import "log/slog"

// maskedValue is what a Secret shows in a log record.
//
// @created-by T011
// @spec FR-026
const maskedValue = "***"

// Secret is a configuration value that must never appear in a log.
//
// @created-by T010
// @modified-by T011
// @spec FR-026
type Secret string

// LogValue implements slog.LogValuer. It returns "***" and never the raw value.
//
// @created-by T010
// @modified-by T011
// @spec FR-026
func (Secret) LogValue() slog.Value {
	return slog.StringValue(maskedValue)
}
