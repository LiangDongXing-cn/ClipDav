//go:build windows

package clipboard

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	cfUnicodeText     = 13
	gmemMoveable      = 0x0002
	wmClose           = 0x0010
	wmDestroy         = 0x0002
	wmClipboardUpdate = 0x031D
	hwndMessage       = ^uintptr(2) // (HWND)-3
)

var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard          = user32.NewProc("OpenClipboard")
	procCloseClipboard         = user32.NewProc("CloseClipboard")
	procEmptyClipboard         = user32.NewProc("EmptyClipboard")
	procGetClipboardData       = user32.NewProc("GetClipboardData")
	procSetClipboardData       = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvail = user32.NewProc("IsClipboardFormatAvailable")
	procAddClipboardListener   = user32.NewProc("AddClipboardFormatListener")
	procRemoveClipboardListen  = user32.NewProc("RemoveClipboardFormatListener")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalSize       = kernel32.NewProc("GlobalSize")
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

type winClipboard struct {
	mu sync.Mutex
}

// New returns the native Windows clipboard implementation.
func New() Clipboard {
	return &winClipboard{}
}

func openClipboardWithRetry() error {
	for i := 0; i < 10; i++ {
		r, _, _ := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("OpenClipboard failed after retries")
}

func (w *winClipboard) ReadText() (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	avail, _, _ := procIsClipboardFormatAvail.Call(cfUnicodeText)
	if avail == 0 {
		return "", nil
	}

	if err := openClipboardWithRetry(); err != nil {
		return "", err
	}
	defer procCloseClipboard.Call()

	h, _, err := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", err
	}

	ptr, _, err := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", err
	}
	defer procGlobalUnlock.Call(h)

	size, _, _ := procGlobalSize.Call(h)
	if size < 2 {
		return "", nil
	}
	maxChars := int(size / 2)
	u16 := unsafe.Slice((*uint16)(unsafe.Add(nil, ptr)), maxChars)
	n := 0
	for n < len(u16) && u16[n] != 0 {
		n++
	}
	return string(utf16.Decode(u16[:n])), nil
}

func (w *winClipboard) WriteText(text string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)

	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return err
	}

	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return err
	}
	dst := unsafe.Slice((*uint16)(unsafe.Add(nil, ptr)), len(u16))
	copy(dst, u16)
	procGlobalUnlock.Call(hMem)

	if err := openClipboardWithRetry(); err != nil {
		procGlobalFree.Call(hMem)
		return err
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()
	r, _, err := procSetClipboardData.Call(cfUnicodeText, hMem)
	if r == 0 {
		procGlobalFree.Call(hMem)
		return err
	}
	// Ownership of hMem transferred to the OS upon SetClipboardData success.
	return nil
}

func (w *winClipboard) Watch(ctx context.Context, onChange func()) error {
	ready := make(chan uintptr, 1)
	errCh := make(chan error, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("ClipDavClipboardWatcher")

		wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
			switch uMsg {
			case wmClipboardUpdate:
				if onChange != nil {
					onChange()
				}
				return 0
			case wmClose:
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
			hwndMessage,
			0,
			hInst,
			0,
		)
		if hwnd == 0 {
			errCh <- err
			return
		}

		ok, _, err := procAddClipboardListener.Call(hwnd)
		if ok == 0 {
			procDestroyWindow.Call(hwnd)
			errCh <- err
			return
		}
		defer procRemoveClipboardListen.Call(hwnd)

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
