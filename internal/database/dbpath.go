package database

import (
	"os"
	"path/filepath"
)

// DefaultDBPath returns the event database location inside the user config
// directory, falling back to the current directory when it cannot be resolved.
func DefaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "mount_panel.db"
	}
	return filepath.Join(dir, "mount_panel", "events.db")
}
