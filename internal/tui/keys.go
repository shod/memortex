package tui

import keybind "charm.land/bubbles/v2/key"

// keyMap holds the key bindings (contracts/cli.md, "Screens and keys").
//
// @created-by T009
// @modified-by T010
// @modified-by T019
type keyMap struct {
	Search keybind.Binding
	Feed   keybind.Binding
	Status keybind.Binding
	Retry  keybind.Binding
	Help   keybind.Binding
	Quit   keybind.Binding
	Info   keybind.Binding // status screen: toggle the info block (T015)

	// Search screen keys (T018).
	Tab     keybind.Binding
	Project keybind.Binding
	Type    keybind.Binding
	More    keybind.Binding
	Up      keybind.Binding
	Down    keybind.Binding

	// Card screen keys (T019).
	Back     keybind.Binding
	PageUp   keybind.Binding
	PageDown keybind.Binding
	Top      keybind.Binding
	Bottom   keybind.Binding
}

// defaultKeys returns the global bindings of contracts/cli.md. The keys of
// single screens come with the screens.
//
// @created-by T009
// @modified-by T010
func defaultKeys() keyMap {
	return keyMap{
		Search: keybind.NewBinding(keybind.WithKeys("1"), keybind.WithHelp("1", "search")),
		Feed:   keybind.NewBinding(keybind.WithKeys("2"), keybind.WithHelp("2", "recent")),
		Status: keybind.NewBinding(keybind.WithKeys("3"), keybind.WithHelp("3", "status")),
		Retry:  keybind.NewBinding(keybind.WithKeys("r"), keybind.WithHelp("r", "retry")),
		Help:   keybind.NewBinding(keybind.WithKeys("?"), keybind.WithHelp("?", "help")),
		Quit:   keybind.NewBinding(keybind.WithKeys("q", "ctrl+c"), keybind.WithHelp("q", "quit")),
		Info:   keybind.NewBinding(keybind.WithKeys("i"), keybind.WithHelp("i", "info")),

		Tab:     keybind.NewBinding(keybind.WithKeys("tab"), keybind.WithHelp("tab", "focus")),
		Project: keybind.NewBinding(keybind.WithKeys("p"), keybind.WithHelp("p", "project")),
		Type:    keybind.NewBinding(keybind.WithKeys("t"), keybind.WithHelp("t", "type")),
		More:    keybind.NewBinding(keybind.WithKeys("+"), keybind.WithHelp("+", "more")),
		Up:      keybind.NewBinding(keybind.WithKeys("up", "k"), keybind.WithHelp("↑/k", "up")),
		Down:    keybind.NewBinding(keybind.WithKeys("down", "j"), keybind.WithHelp("↓/j", "down")),

		Back:     keybind.NewBinding(keybind.WithKeys("esc", "backspace"), keybind.WithHelp("esc", "back")),
		PageUp:   keybind.NewBinding(keybind.WithKeys("pgup"), keybind.WithHelp("pgup", "page up")),
		PageDown: keybind.NewBinding(keybind.WithKeys("pgdown"), keybind.WithHelp("pgdn", "page down")),
		Top:      keybind.NewBinding(keybind.WithKeys("home"), keybind.WithHelp("home", "top")),
		Bottom:   keybind.NewBinding(keybind.WithKeys("end"), keybind.WithHelp("end", "bottom")),
	}
}

// focusSearch is the "/" key: open the search screen and focus the query field.
//
// @created-by T010
var focusSearch = keybind.NewBinding(keybind.WithKeys("/"), keybind.WithHelp("/", "search"))

// forceQuit is ctrl+c, which quits even in a text field (FR-052).
//
// @created-by T010
var forceQuit = keybind.NewBinding(keybind.WithKeys("ctrl+c"))

// Display-only bindings of the short help line (contracts/cli.md, "Screen layout").
//
// @created-by review-phase-3
var (
	helpEnterSearch = keybind.NewBinding(keybind.WithKeys("enter"), keybind.WithHelp("enter", "search"))
	helpTabList     = keybind.NewBinding(keybind.WithKeys("tab"), keybind.WithHelp("tab", "list"))
	helpForceQuit   = keybind.NewBinding(keybind.WithKeys("ctrl+c"), keybind.WithHelp("ctrl+c", "quit"))
	helpPickMove    = keybind.NewBinding(keybind.WithKeys("up"), keybind.WithHelp("↑↓", "move"))
	helpPickChoose  = keybind.NewBinding(keybind.WithKeys("enter"), keybind.WithHelp("enter", "choose"))
	helpPickClose   = keybind.NewBinding(keybind.WithKeys("esc"), keybind.WithHelp("esc", "close"))
	helpCardScroll  = keybind.NewBinding(keybind.WithKeys("up"), keybind.WithHelp("↑↓", "scroll"))
	helpCardRelated = keybind.NewBinding(keybind.WithKeys("tab"), keybind.WithHelp("tab", "related"))
	helpCardOpen    = keybind.NewBinding(keybind.WithKeys("enter"), keybind.WithHelp("enter", "open"))
	helpFeedMove    = keybind.NewBinding(keybind.WithKeys("up"), keybind.WithHelp("↑↓", "move"))
)

// shortHelp lists the bindings of the bottom line for the current screen and
// focus (FR-050). While the query field or a picker has the focus, only the keys
// that work there are listed, because letters are typed into the field.
//
// @created-by T010
// @modified-by review-phase-3
// @modified-by T028
func (k keyMap) shortHelp(sc screen, inputFocused, picker bool) []keybind.Binding {
	switch {
	case (sc == screenSearch || sc == screenFeed) && picker:
		return []keybind.Binding{helpPickMove, helpPickChoose, helpPickClose}
	case sc == screenSearch && inputFocused:
		return []keybind.Binding{helpEnterSearch, helpTabList, helpForceQuit}
	case sc == screenSearch:
		return []keybind.Binding{helpEnterSearch, k.Tab, k.Project, k.Type, k.More, k.Help, k.Quit}
	case sc == screenFeed:
		return []keybind.Binding{helpFeedMove, helpCardOpen, k.Project, k.Help, k.Quit}
	case sc == screenCard:
		return []keybind.Binding{helpCardScroll, helpCardRelated, helpCardOpen, k.Back, k.Help, k.Quit}
	case sc == screenStatus:
		return []keybind.Binding{k.Search, k.Feed, k.Status, k.Info, k.Help, k.Quit}
	}
	return []keybind.Binding{k.Search, k.Feed, k.Status, k.Help, k.Quit}
}

// fullHelp lists the bindings of the full help.
//
// @created-by T010
// @modified-by review-phase-3
func (k keyMap) fullHelp() []keybind.Binding {
	return []keybind.Binding{k.Search, focusSearch, k.Feed, k.Status, k.Retry, k.Info, k.Help, k.Quit, k.Tab, k.Project, k.Type, k.More, k.Up, k.Down, k.Back, k.PageUp, k.PageDown, k.Top, k.Bottom}
}
