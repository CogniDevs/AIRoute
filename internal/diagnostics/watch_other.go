//go:build !windows

package diagnostics

import "context"

// StartNetworkWatcher is a no-op on non-Windows platforms.
func StartNetworkWatcher(_ context.Context, _ func()) {}
