//go:build !windows

package platform

// otherAutostart reports that autostart is not supported on this platform.
//
// @created-by T039
// @spec FR-022
type otherAutostart struct{}

// NewAutostart returns the autostart implementation for this platform.
//
// @created-by T039
// @spec FR-022
func NewAutostart() Autostart { return otherAutostart{} }

// Install always returns ErrUnsupported.
//
// @created-by T039
// @spec FR-022
func (otherAutostart) Install(_, _ string) error { return ErrUnsupported }

// Uninstall always returns ErrUnsupported.
//
// @created-by T039
// @spec FR-022
func (otherAutostart) Uninstall(_ string) error { return ErrUnsupported }

// Status returns ErrUnsupported with Supported=false.
//
// @created-by T039
// @spec FR-022
func (otherAutostart) Status(_ string) (AutostartInfo, error) {
	return AutostartInfo{}, ErrUnsupported
}
