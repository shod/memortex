package carder

import (
	"context"
	"sync"
)

// scripted is one scripted result of fakeProvider.Call.
type scripted struct {
	resp Response
	err  error
}

// fakeProvider is a scripted Provider for tests.
//
// @created-by T013
type fakeProvider struct {
	mu       sync.Mutex
	name     string
	readyErr error
	script   []scripted
	calls    int
	requests []Request
	// block, when set, makes Call wait for a close or a send on it, or for ctx.Done().
	block chan struct{}
}

var _ Provider = (*fakeProvider)(nil)

// newFakeProvider returns a fake with the name "fake" and an empty script.
func newFakeProvider() *fakeProvider {
	return &fakeProvider{name: "fake"}
}

// push appends a scripted answer.
func (f *fakeProvider) push(resp Response) *fakeProvider {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append(f.script, scripted{resp: resp})
	return f
}

// pushErr appends a scripted error.
func (f *fakeProvider) pushErr(err error) *fakeProvider {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.script = append(f.script, scripted{err: err})
	return f
}

// Name returns the fake name.
func (f *fakeProvider) Name() string { return f.name }

// Ready returns the configured readiness error.
func (f *fakeProvider) Ready(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.readyErr
}

// Call records the request and returns the next scripted result.
func (f *fakeProvider) Call(ctx context.Context, req Request) (Response, error) {
	f.mu.Lock()
	f.calls++
	f.requests = append(f.requests, cloneRequest(req))
	block := f.block
	f.mu.Unlock()

	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return Response{}, ctx.Err()
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.script) == 0 {
		return Response{}, &CallError{Kind: "fake", SafeMsg: "script is empty"}
	}
	next := f.script[0]
	f.script = f.script[1:]
	return next.resp, next.err
}

// callCount returns the number of Call invocations.
func (f *fakeProvider) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// recorded returns a copy of the recorded requests.
func (f *fakeProvider) recorded() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Request, len(f.requests))
	copy(out, f.requests)
	return out
}

// cloneRequest copies the byte slice so later changes do not alter the record.
func cloneRequest(r Request) Request {
	r.Schema = append([]byte(nil), r.Schema...)
	return r
}
