package panel

import "context"

// SideStatus is the view value of the side status block: the state of the
// daemon and of the sync, and the panel listen address.
//
// @created-by T007
// @spec FR-012
type SideStatus struct {
	Daemon  StateBadge
	Sync    StateBadge
	Address string
}

// sideKey is the cache key of the side status view.
const sideKey = "side"

// sideStatus loads the side status block. addr is the panel listen address.
// The Daemon badge follows the state of the daemon link. The Sync badge comes
// from the last good status answer, so it survives a daemon that is down.
//
// @created-by T007
// @modified-by T013
// @spec FR-012
func (v *views) sideStatus(ctx context.Context, addr string) SideStatus {
	pv := loadView(v, sideKey, func() (SideStatus, error) {
		st, err := v.be.Status(ctx)
		if err != nil {
			return SideStatus{}, err
		}
		word := "running"
		if st.Paused {
			word = "paused"
		}
		return SideStatus{Sync: stateOf(word)}, nil
	})
	got, _ := pv.Data.(SideStatus)
	out := SideStatus{Sync: got.Sync, Address: addr}
	if out.Sync.Word == "" {
		out.Sync = stateOf("unknown")
	}
	switch pv.Banner {
	case bannerNone:
		out.Daemon = stateOf("running")
	case bannerDaemonDown:
		out.Daemon = stateOf("down")
	default:
		out.Daemon = stateOf("error")
	}
	return out
}

// side loads the side status block with the panel listen address.
//
// @created-by T013
// @spec FR-012
func (v *views) side(ctx context.Context) SideStatus { return v.sideStatus(ctx, v.addr) }
