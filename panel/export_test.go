package panel

// SetSessionWatcherDisabled turns the per-request session watcher off or on.
// It exists only in test binaries, so benchmarks can measure the watcher cost.
func SetSessionWatcherDisabled(off bool) { sessionWatcherOff.Store(off) }
