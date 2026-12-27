package carder

import (
	"context"
	"errors"
	"fmt"
)

// Factory builds one provider. The composition root (internal/app) registers
// one factory per provider name, because the provider packages import this
// package and so this package cannot import them.
//
// @created-by T046
// @spec FR-014 FR-017
type Factory func() Provider

// Deps holds what NewProvider needs: the factories by provider name.
//
// @created-by T046
// @spec FR-014 FR-017
type Deps struct {
	Factories map[string]Factory
}

// unavailable is a provider that is never ready.
type unavailable struct {
	name   string
	reason string
}

// Name returns the requested provider name.
func (u unavailable) Name() string { return u.name }

// Ready always reports ErrNotReady with the safe reason.
func (u unavailable) Ready(context.Context) error { return NotReady(u.reason) }

// Call is never reached: the carder takes no batch while Ready fails.
func (u unavailable) Call(context.Context, Request) (Response, error) {
	return Response{}, NotReady(u.reason)
}

// NewProvider returns the provider for the llm.provider value name. An unknown
// name gives a provider whose Ready wraps ErrNotReady.
//
// @created-by T046
// @modified-by T048
// @spec FR-014 FR-017
func NewProvider(name string, deps Deps) Provider {
	if f, ok := deps.Factories[name]; ok && f != nil {
		return f()
	}

	return unavailable{name: name, reason: fmt.Sprintf("unknown provider %q", name)}
}

// WithDeps lets the carder pick the provider by the llm.provider setting at
// every batch. Without it the carder keeps the provider passed to New.
//
// @created-by T046
// @modified-by T048
// @spec FR-020
func WithDeps(d Deps) Option {
	return func(c *Carder) { c.deps = &d }
}

// notReadyReason returns the safe reason of an ErrNotReady error, or the
// shortened error text for any other error.
//
// @created-by T048
// @spec FR-017
func notReadyReason(err error) string {
	var nr *notReadyError
	if errors.As(err, &nr) {
		return nr.reason
	}

	return errorText(err.Error(), maxErrorChars)
}
