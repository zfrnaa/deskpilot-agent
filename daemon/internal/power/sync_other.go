//go:build !windows

package power

import "deskpilot/daemon/internal/db"

// Sync is a no-op stub on non-Windows platforms.
func Sync(cfg Config, store *db.Store, opts SyncOptions) SyncResult {
	return SyncResult{
		PowerSource: "ac",
		TargetMode:  "normal",
		DryRun:      opts.DryRun,
	}
}
