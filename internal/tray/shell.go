package tray

// Shell is the seam between the tray logic and the OS tray. Only the systray
// adapter implements it; tests use a fake.
//
// @created-by T006
// @spec FR-010
type Shell interface {
	// SetIcon changes the tray icon.
	SetIcon(IconState)
	// SetTooltip changes the tooltip text.
	SetTooltip(string)
	// SetMenu replaces the menu items (text and enabled state).
	SetMenu(Menu)
	// Clicks delivers the ID of each clicked menu item.
	Clicks() <-chan MenuItemID
	// ShowMessage shows a short message to the user.
	ShowMessage(text string)
	// Quit stops the tray loop and removes the icon.
	Quit()
}
