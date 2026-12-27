package tray

// IconState is the look of the tray icon (spec FR-010, FR-011).
//
// @created-by T006
// @spec FR-010
// @spec FR-011
type IconState string

// Icon states. The values are stable names used in logs and tests.
//
// @created-by T006
const (
	IconIdle         IconState = "idle"
	IconSyncing      IconState = "syncing"
	IconWarning      IconState = "warning"
	IconPaused       IconState = "paused"
	IconNotAvailable IconState = "not_available"
)

// MenuItemID names one menu item (data-model.md, Menu).
//
// @created-by T006
// @spec FR-020
type MenuItemID string

// Menu item identifiers.
//
// @created-by T006
const (
	MenuVersion     MenuItemID = "version"      // daemon version and edition, always disabled (T004)
	MenuMCPFailures MenuItemID = "mcp_failures" // info line, always disabled (T057)
	MenuSync        MenuItemID = "sync"
	MenuPause       MenuItemID = "pause"
	MenuOpenUI      MenuItemID = "open_ui"
	MenuLogs        MenuItemID = "logs"
	MenuDaemon      MenuItemID = "daemon"
	MenuExit        MenuItemID = "exit"
)

// MenuItem is one entry of the tray menu: its text and whether it can be
// clicked.
//
// @created-by T006
// @spec FR-020
type MenuItem struct {
	ID      MenuItemID
	Text    string
	Enabled bool
}

// Menu is the full tray menu in display order. The Shell draws separators
// between the groups (sync/pause, open_ui/logs, daemon, exit) itself.
//
// @created-by T006
// @spec FR-020
type Menu struct {
	Items []MenuItem
}
