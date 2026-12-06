//go:build windows

package diagnostics

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const registryWatchDebounce = 500 * time.Millisecond

type regWatchTarget struct {
	root windows.Handle
	path string
}

var windowsWatchTargets = []regWatchTarget{
	{root: windows.HKEY_LOCAL_MACHINE, path: `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`},
	{root: windows.HKEY_LOCAL_MACHINE, path: `SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters`},
	{root: windows.HKEY_CURRENT_USER, path: `Software\Microsoft\Windows\CurrentVersion\Internet Settings`},
}

// StartNetworkWatcher listens for Windows TCP/IP and Internet Settings registry changes
// via RegNotifyChangeKeyValue and invokes onChange (debounced) until ctx is cancelled.
func StartNetworkWatcher(ctx context.Context, onChange func()) {
	if ctx == nil || onChange == nil {
		return
	}

	nudge := make(chan struct{}, 1)
	var wg sync.WaitGroup

	for _, t := range windowsWatchTargets {
		wg.Add(1)
		go func(target regWatchTarget) {
			defer wg.Done()
			watchRegistryKey(ctx, target.root, target.path, nudge)
		}(t)
	}

	go func() {
		defer wg.Wait()
		for {
			select {
			case <-ctx.Done():
				return
			case <-nudge:
				onChange()
			}
		}
	}()
}

func watchRegistryKey(ctx context.Context, root windows.Handle, path string, nudge chan<- struct{}) {
	sub, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	var key windows.Handle
	if err := windows.RegOpenKeyEx(root, sub, 0, windows.KEY_NOTIFY|windows.KEY_READ, &key); err != nil {
		return
	}
	defer func() { _ = windows.RegCloseKey(key) }()

	ev, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(ev) }()

	const filter = uint32(windows.REG_NOTIFY_CHANGE_NAME | windows.REG_NOTIFY_CHANGE_LAST_SET)
	for ctx.Err() == nil {
		if err := windows.RegNotifyChangeKeyValue(key, true, filter, ev, true); err != nil {
			return
		}
		if !waitRegistryEvent(ctx, ev) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(registryWatchDebounce):
		}
		select {
		case nudge <- struct{}{}:
		default:
		}
	}
}

func waitRegistryEvent(ctx context.Context, ev windows.Handle) bool {
	for {
		status, err := windows.WaitForSingleObject(ev, 500)
		if err != nil {
			return false
		}
		if status == uint32(windows.WAIT_OBJECT_0) {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
	}
}
