package scheduler

// SafeErrorText exposes safeErrorText to the external tests.
//
// @created-by T031
// @spec FR-026
var SafeErrorText = safeErrorText

// SourceStarted reports whether a run of the source was ever started. Call it
// only after Run returned: states belong to the Run goroutine.
//
// @created-by T035
func (s *Scheduler) SourceStarted(id int64) bool {
	st := s.states[id]
	return st != nil && st.started
}
