//go:build windows

package tray

import (
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmUpdateTooltip = wmApp + 2
	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmNull          = 0x0000
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfChecked   = 0x00000008

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	idiApplication = 32512
	lrDefaultColor = 0x00000000
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procLoadIconW              = user32.NewProc("LoadIconW")
	procCreateIconFromResEx    = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct {
	x int32
	y int32
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

type platformTray struct {
	hwnd  uintptr
	hIcon uintptr
	nid   notifyIconDataW
	done  chan struct{}
	mu    sync.Mutex
}

var (
	trayRegistryMu sync.RWMutex
	trayRegistry   = make(map[uintptr]*Manager)
)

func registerManager(hwnd uintptr, m *Manager) {
	trayRegistryMu.Lock()
	trayRegistry[hwnd] = m
	trayRegistryMu.Unlock()
}

func unregisterManager(hwnd uintptr) {
	trayRegistryMu.Lock()
	delete(trayRegistry, hwnd)
	trayRegistryMu.Unlock()
}

func lookupManager(hwnd uintptr) *Manager {
	trayRegistryMu.RLock()
	m := trayRegistry[hwnd]
	trayRegistryMu.RUnlock()
	return m
}

func (m *Manager) startPlatform() bool {
	ready := make(chan bool, 1)
	done := make(chan struct{})

	m.platform.mu.Lock()
	m.platform.done = done
	m.platform.mu.Unlock()

	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				select {
				case ready <- false:
				default:
				}
			}
		}()

		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := windows.UTF16PtrFromString("AIRouteTrayWindowClass")
		wndName, _ := windows.UTF16PtrFromString("AIRouteTray")

		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   syscall.NewCallback(trayWndProc),
			hInstance:     hInst,
			lpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwnd, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(wndName)),
			0, 0, 0, 0, 0,
			0, 0, hInst, 0,
		)
		if hwnd == 0 {
			ready <- false
			return
		}

		hIcon := loadTrayIcon(m.icoBytes)
		m.platform.mu.Lock()
		m.platform.hwnd = hwnd
		m.platform.hIcon = hIcon
		m.platform.nid = notifyIconDataW{
			cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
			hWnd:             hwnd,
			uID:              1,
			uFlags:           nifMessage | nifIcon | nifTip,
			uCallbackMessage: wmTrayCallback,
			hIcon:            hIcon,
		}
		copyTip(&m.platform.nid.szTip, FormatTooltip(m.currentProxyState()))
		nidCopy := m.platform.nid
		m.platform.mu.Unlock()

		registerManager(hwnd, m)
		defer unregisterManager(hwnd)

		ret, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nidCopy)))
		if ret == 0 {
			procDestroyWindow.Call(hwnd)
			if hIcon != 0 {
				procDestroyIcon.Call(hIcon)
			}
			ready <- false
			return
		}

		ready <- true

		var message msg
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
		}
	}()

	return <-ready
}

func (m *Manager) updatePlatform(running bool, addr string) {
	m.platform.mu.Lock()
	hwnd := m.platform.hwnd
	copyTip(&m.platform.nid.szTip, FormatTooltip(running, addr))
	m.platform.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmUpdateTooltip, 0, 0)
	}
}

func (m *Manager) stopPlatform() {
	m.platform.mu.Lock()
	hwnd := m.platform.hwnd
	done := m.platform.done
	m.platform.mu.Unlock()

	if hwnd != 0 {
		ret, _, _ := procPostMessageW.Call(hwnd, wmClose, 0, 0)
		if ret != 0 && done != nil {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	m := lookupManager(hwnd)

	switch uMsg {
	case wmTrayCallback:
		if m == nil {
			return 0
		}
		switch uint32(lParam) {
		case wmLButtonUp, wmLButtonDblClk:
			m.triggerShowWindow()
		case wmRButtonUp, wmContextMenu:
			m.showContextMenu(hwnd)
		}
		return 0

	case wmUpdateTooltip:
		if m != nil {
			m.platform.mu.Lock()
			nidCopy := m.platform.nid
			m.platform.mu.Unlock()
			procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nidCopy)))
		}
		return 0

	case wmCommand:
		if m != nil {
			cmdID := int(wParam & 0xFFFF)
			switch cmdID {
			case menuIDShow:
				m.triggerShowWindow()
			case menuIDToggleProxy:
				m.triggerToggleProxy()
			case menuIDQuit:
				m.triggerQuit()
			}
		}
		return 0

	case wmClose:
		if m != nil {
			m.platform.mu.Lock()
			nidCopy := m.platform.nid
			hIcon := m.platform.hIcon
			m.platform.hwnd = 0
			m.platform.hIcon = 0
			m.platform.mu.Unlock()

			procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nidCopy)))
			if hIcon != 0 {
				procDestroyIcon.Call(hIcon)
			}
		}
		procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func (m *Manager) showContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	running, addr := m.currentProxyState()

	showLabel, _ := windows.UTF16PtrFromString("Show Window")
	proxyLabel, _ := windows.UTF16PtrFromString(FormatProxyMenuLabel(running, addr))
	quitLabel, _ := windows.UTF16PtrFromString("Quit")

	procAppendMenuW.Call(hMenu, mfString, menuIDShow, uintptr(unsafe.Pointer(showLabel)))
	proxyFlags := uintptr(mfString)
	if running {
		proxyFlags |= mfChecked
	}
	procAppendMenuW.Call(hMenu, proxyFlags, menuIDToggleProxy, uintptr(unsafe.Pointer(proxyLabel)))
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hMenu, mfString, menuIDQuit, uintptr(unsafe.Pointer(quitLabel)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func copyTip(dst *[128]uint16, text string) {
	u16, err := windows.UTF16FromString(text)
	if err != nil {
		return
	}
	for i := range dst {
		dst[i] = 0
	}
	n := len(u16)
	if n > len(dst) {
		n = len(dst)
		u16[n-1] = 0
	}
	copy(dst[:n], u16[:n])
}

func loadTrayIcon(icoBytes []byte) uintptr {
	if len(icoBytes) > 22 {
		count := int(binary.LittleEndian.Uint16(icoBytes[4:6]))
		if count > 0 && len(icoBytes) >= 6+count*16 {
			// Pick the first 16x16 or 32x32 entry, defaulting to entry 0.
			bestIdx := 0
			for i := 0; i < count; i++ {
				off := 6 + i*16
				w := icoBytes[off]
				if w == 32 || w == 16 {
					bestIdx = i
					break
				}
			}
			off := 6 + bestIdx*16
			size := binary.LittleEndian.Uint32(icoBytes[off+8 : off+12])
			imgOffset := binary.LittleEndian.Uint32(icoBytes[off+12 : off+16])
			if int(imgOffset)+int(size) <= len(icoBytes) && size > 0 {
				hIcon, _, _ := procCreateIconFromResEx.Call(
					uintptr(unsafe.Pointer(&icoBytes[imgOffset])),
					uintptr(size),
					1,          // TRUE for icon
					0x00030000, // Win32 icon version
					32, 32,
					lrDefaultColor,
				)
				if hIcon != 0 {
					return hIcon
				}
			}
		}
	}

	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hIcon
}
