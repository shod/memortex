package platform

// DaemonStartCommand returns the argument list that starts the daemon for the
// tray. It is {exe, "run"} plus the optional --config and --data-dir
// arguments; empty overrides are left out. On Windows StartDetached starts it
// without a console window. The autostart command line (Command) is not used
// here: its conhost wrapper does not start the daemon when the tray starts it.
//
// @created-by T025
// @modified-by T033
// @spec FR-025
func DaemonStartCommand(goos, systemRoot, exe string, o Overrides) []string {
	argv := []string{exe, "run"}
	if o.ConfigPath != "" {
		argv = append(argv, "--config", o.ConfigPath)
	}
	if o.DataDir != "" {
		argv = append(argv, "--data-dir", o.DataDir)
	}
	return argv
}
