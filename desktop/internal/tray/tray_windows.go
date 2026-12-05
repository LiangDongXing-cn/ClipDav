//go:build windows

package tray

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"clipdav/internal/syncer"
)

const (
	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nimSetVersion = 0x00000004

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	wmApp        = 0x8000
	wmTrayIcon   = wmApp + 1
	wmTrayUpdate = wmApp + 2
	// WMReloadConfig instructs the running tray window to reload config.json from disk.
	WMReloadConfig = wmApp + 3
	// TrayWindowClassName is the Win32 window class name used for IPC lookup.
	TrayWindowClassName = "ClipDavTrayWindow"
	wmNull              = 0x0000
	wmClose      = 0x0010
	wmDestroy    = 0x0002
	wmCommand    = 0x0111
	wmRButtonUp  = 0x0205
	wmLButtonUp  = 0x0202

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001
	mfChecked   = 0x00000008

	tpmLeftAlign   = 0x0000
	tpmBottomAlign = 0x0020
	tpmRightButton = 0x0002

	idStatusText   = 1000
	idOpenSettings = 1007
	idSyncNow      = 1001
	idPause        = 1002
	idAutostart    = 1003
	idOpenConfig   = 1004
	idReload       = 1005
	idQuit         = 1006
)

var (
	user32                    = syscall.NewLazyDLL("user32.dll")
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	shell32                   = syscall.NewLazyDLL("shell32.dll")
	procRegisterClassExW      = user32.NewProc("RegisterClassExW")
	procCreateWindowExW       = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProcW        = user32.NewProc("DefWindowProcW")
	procGetMessageW           = user32.NewProc("GetMessageW")
	procTranslateMessage      = user32.NewProc("TranslateMessage")
	procDispatchMessageW      = user32.NewProc("DispatchMessageW")
	procPostMessageW          = user32.NewProc("PostMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	procDestroyMenu           = user32.NewProc("DestroyMenu")
	procAppendMenuW           = user32.NewProc("AppendMenuW")
	procTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procCreateIconFromResEx   = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon           = user32.NewProc("DestroyIcon")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct {
	X, Y int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize            uint32
	HWnd              uintptr
	UID               uint32
	UFlags            uint32
	UCallbackMessage  uint32
	HIcon             uintptr
	SzTip             [128]uint16
	DwState           uint32
	DwStateMask       uint32
	SzInfo            [256]uint16
	UVersionOrTimeout uint32
	SzInfoTitle       [64]uint16
	DwInfoFlags       uint32
	GuidItem          [16]byte
	HBalloonIcon      uintptr
}

type winTray struct {
	cb         Callbacks
	mu         sync.Mutex
	hwnd       uintptr
	state      syncer.State
	statusLine string
	icons      map[syncer.State]uintptr
}

// New returns the Windows notification-area tray implementation.
func New(cb Callbacks) Tray {
	return &winTray{
		cb:         cb,
		state:      syncer.StateConnected,
		statusLine: "启动中...",
		icons:      make(map[syncer.State]uintptr),
	}
}

func (t *winTray) UpdateState(state syncer.State, statusLine string) {
	t.mu.Lock()
	t.state = state
	t.statusLine = statusLine
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmTrayUpdate, 0, 0)
	}
}

func (t *winTray) Run(ctx context.Context) error {
	ready := make(chan uintptr, 1)
	errCh := make(chan error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		t.loadIcons()
		defer t.destroyIcons()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString(TrayWindowClassName)
		taskbarMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		taskbarCreatedMsg, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(taskbarMsgName)))

		var nid notifyIconDataW
		addIcon := func(hwnd uintptr) {
			t.mu.Lock()
			st := t.state
			line := t.statusLine
			t.mu.Unlock()

			nid = notifyIconDataW{
				CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
				HWnd:             hwnd,
				UID:              1,
				UFlags:           nifMessage | nifIcon | nifTip,
				UCallbackMessage: wmTrayIcon,
				HIcon:            t.icons[st],
			}
			copyUTF16(nid.SzTip[:], fmt.Sprintf("ClipDav - %s", line))
			procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
			nid.UVersionOrTimeout = 4
			procShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(&nid)))
		}

		updateIcon := func(hwnd uintptr) {
			t.mu.Lock()
			st := t.state
			line := t.statusLine
			t.mu.Unlock()

			nid.CbSize = uint32(unsafe.Sizeof(notifyIconDataW{}))
			nid.HWnd = hwnd
			nid.UID = 1
			nid.UFlags = nifIcon | nifTip
			nid.HIcon = t.icons[st]
			copyUTF16(nid.SzTip[:], fmt.Sprintf("ClipDav - %s", line))
			procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		}

		wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
			if taskbarCreatedMsg != 0 && uMsg == uint32(taskbarCreatedMsg) {
				addIcon(hwnd)
				return 0
			}
			switch uMsg {
			case WMReloadConfig:
				if t.cb.OnReloadConfig != nil {
					go t.cb.OnReloadConfig()
				}
				return 0
			case wmTrayUpdate:
				updateIcon(hwnd)
				return 0
			case wmTrayIcon:
				event := uint32(lParam & 0xFFFF)
				switch event {
				case wmRButtonUp:
					t.showContextMenu(hwnd)
				case wmLButtonUp:
					if t.cb.OnOpenSettings != nil {
						go t.cb.OnOpenSettings()
					} else if t.cb.OnSyncNow != nil {
						go t.cb.OnSyncNow()
					}
				}
				return 0
			case wmCommand:
				id := int(wParam & 0xFFFF)
				t.handleCommand(id)
				return 0
			case wmClose:
				nid.CbSize = uint32(unsafe.Sizeof(notifyIconDataW{}))
				nid.HWnd = hwnd
				nid.UID = 1
				procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
				procDestroyWindow.Call(hwnd)
				return 0
			case wmDestroy:
				procPostQuitMessage.Call(0)
				return 0
			default:
				r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
				return r
			}
		})

		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   wndProc,
			HInstance:     hInst,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwnd, _, err := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(className)),
			0,
			0, 0, 0, 0,
			0,
			0,
			hInst,
			0,
		)
		if hwnd == 0 {
			errCh <- err
			return
		}

		t.mu.Lock()
		t.hwnd = hwnd
		t.mu.Unlock()

		addIcon(hwnd)
		ready <- hwnd

		var m msg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		errCh <- nil
	}()

	var hwnd uintptr
	select {
	case err := <-errCh:
		return err
	case hwnd = <-ready:
	}

	select {
	case <-ctx.Done():
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
		return <-errCh
	case err := <-errCh:
		return err
	}
}

func (t *winTray) showContextMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	t.mu.Lock()
	statusLine := t.statusLine
	t.mu.Unlock()

	paused := t.cb.IsPaused != nil && t.cb.IsPaused()
	autostartOn := t.cb.IsAutostart != nil && t.cb.IsAutostart()

	appendItem := func(flags uintptr, id uintptr, text string) {
		var ptr uintptr
		if text != "" {
			p, _ := syscall.UTF16PtrFromString(text)
			ptr = uintptr(unsafe.Pointer(p))
		}
		procAppendMenuW.Call(menu, flags, id, ptr)
	}

	appendItem(mfString|mfGrayed, idStatusText, "状态: "+statusLine)
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, idOpenSettings, "打开设置界面")
	appendItem(mfString, idSyncNow, "立即同步")

	pauseFlags := uintptr(mfString)
	if paused {
		pauseFlags |= mfChecked
	}
	appendItem(pauseFlags, idPause, "暂停同步")

	autoFlags := uintptr(mfString)
	if autostartOn {
		autoFlags |= mfChecked
	}
	appendItem(autoFlags, idAutostart, "开机自启")

	appendItem(mfSeparator, 0, "")
	appendItem(mfString, idOpenConfig, "打开配置文件")
	appendItem(mfString, idReload, "重载配置")
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, idQuit, "退出后台服务")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(menu, tpmLeftAlign|tpmBottomAlign|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func (t *winTray) handleCommand(id int) {
	switch id {
	case idOpenSettings:
		if t.cb.OnOpenSettings != nil {
			go t.cb.OnOpenSettings()
		}
	case idSyncNow:
		if t.cb.OnSyncNow != nil {
			go t.cb.OnSyncNow()
		}
	case idPause:
		if t.cb.OnTogglePause != nil {
			go func() { _ = t.cb.OnTogglePause() }()
		}
	case idAutostart:
		if t.cb.OnToggleAutostart != nil {
			go func() { _, _ = t.cb.OnToggleAutostart() }()
		}
	case idOpenConfig:
		if t.cb.OnOpenConfig != nil {
			go t.cb.OnOpenConfig()
		}
	case idReload:
		if t.cb.OnReloadConfig != nil {
			go t.cb.OnReloadConfig()
		}
	case idQuit:
		if t.cb.OnQuit != nil {
			t.cb.OnQuit()
		}
	}
}

func (t *winTray) loadIcons() {
	states := []syncer.State{
		syncer.StateUnconfigured,
		syncer.StateConnected,
		syncer.StateSyncing,
		syncer.StatePaused,
		syncer.StateError,
	}
	for _, st := range states {
		pngBytes, err := RenderPNG(st)
		if err != nil || len(pngBytes) == 0 {
			continue
		}
		hIcon, _, _ := procCreateIconFromResEx.Call(
			uintptr(unsafe.Pointer(&pngBytes[0])),
			uintptr(len(pngBytes)),
			1,
			0x00030000,
			32,
			32,
			0,
		)
		if hIcon != 0 {
			t.icons[st] = hIcon
		}
	}
}

func (t *winTray) destroyIcons() {
	for _, h := range t.icons {
		if h != 0 {
			procDestroyIcon.Call(h)
		}
	}
}

func copyUTF16(dst []uint16, s string) {
	u := utf16.Encode([]rune(s))
	max := len(dst) - 1
	if len(u) > max {
		u = u[:max]
	}
	copy(dst, u)
	dst[len(u)] = 0
}
