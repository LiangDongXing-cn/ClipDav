//go:build windows

package gui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"clipdav/internal/autostart"
	"clipdav/internal/config"
	"clipdav/internal/syncer"
	"clipdav/internal/tray"
	"clipdav/internal/webdav"
)

const (
	settingsClassName = "ClipDavSettingsWindow"

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsChild       = 0x40000000
	wsTabStop     = 0x00010000

	esAutoHScroll = 0x0080
	esPassword    = 0x0020
	esNumber      = 0x2000

	bsAutoCheckBox = 0x00000003
	bsOwnerDraw    = 0x0000000B
	ssLeft         = 0x00000000

	bmGetCheck  = 0x00F0
	bmSetCheck  = 0x00F1
	bstChecked  = 1
	odsSelected = 0x0001
	odsDisabled = 0x0004

	emSetPasswordChar = 0x00CC

	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmApp            = 0x8000
	wmAsyncTestDone  = wmApp + 10

	bnClicked = 0
	swRestore = 9
	swShow    = 5

	smCxScreen     = 0
	smCyScreen     = 1
	smCxIcon       = 11
	smCyIcon       = 12
	smCxSmIcon     = 49
	smCySmIcon     = 50
	imageIcon      = 1
	lrDefaultColor = 0x0000

	transparentBk  = 1
	opaqueBk       = 2
	defaultCharset = 1
	clearTypeQual  = 5
	fwNormal       = 400
	fwBold         = 700
	idcArrow       = 32512
	psSolid        = 0
	nullBrush      = 5
	dtCenter       = 0x0001
	dtRight        = 0x0002
	dtVCenter      = 0x0004
	dtSingleLine   = 0x0020

	idCancel      = 2
	idEdURL       = 201
	idEdUser      = 202
	idEdPass      = 203
	idChkShowPass = 204
	idEdSecret    = 205
	idChkShowSec  = 206
	idEdInterval  = 207
	idChkAuto     = 208
	idBtnTest     = 209
	idBtnSave     = 210
	idBtnClose    = 211
	idLblStatus   = 212
	idLblField    = 300
	idLblSection  = 301
)

func rgb(r, g, b byte) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

var (
	colPrimary       = rgb(0x25, 0x63, 0xEB)
	colPrimaryDark   = rgb(0x1D, 0x4E, 0xD8)
	colHeaderSub     = rgb(0xDB, 0xEA, 0xFE)
	colWhite         = rgb(0xFF, 0xFF, 0xFF)
	colPageBg        = rgb(0xF1, 0xF5, 0xF9)
	colCardBg        = rgb(0xFF, 0xFF, 0xFF)
	colCardBorder    = rgb(0xE2, 0xE8, 0xF0)
	colInputBorder   = rgb(0xCB, 0xD5, 0xE1)
	colTextPrimary   = rgb(0x0F, 0x17, 0x2A)
	colTextSecondary = rgb(0x64, 0x74, 0x8B)
	colTextDisabled  = rgb(0x94, 0xA3, 0xB8)
	colGreen         = rgb(0x16, 0xA3, 0x4A)
	colAmber         = rgb(0xD9, 0x77, 0x06)
	colRed           = rgb(0xDC, 0x26, 0x26)
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware        = user32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem           = user32.NewProc("GetDpiForSystem")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procFindWindowW               = user32.NewProc("FindWindowW")
	procShowWindow                = user32.NewProc("ShowWindow")
	procSetForegroundWindow       = user32.NewProc("SetForegroundWindow")
	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDestroyWindow             = user32.NewProc("DestroyWindow")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procIsDialogMessageW          = user32.NewProc("IsDialogMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procPostMessageW              = user32.NewProc("PostMessageW")
	procSendMessageW              = user32.NewProc("SendMessageW")
	procPostQuitMessage           = user32.NewProc("PostQuitMessage")
	procGetWindowTextLengthW      = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW            = user32.NewProc("GetWindowTextW")
	procSetWindowTextW            = user32.NewProc("SetWindowTextW")
	procEnableWindow              = user32.NewProc("EnableWindow")
	procSetFocus                  = user32.NewProc("SetFocus")
	procLoadCursorW               = user32.NewProc("LoadCursorW")
	procLoadImageW                = user32.NewProc("LoadImageW")
	procCreateIconFromResEx       = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon               = user32.NewProc("DestroyIcon")
	procGetClientRect             = user32.NewProc("GetClientRect")
	procBeginPaint                = user32.NewProc("BeginPaint")
	procEndPaint                  = user32.NewProc("EndPaint")
	procInvalidateRect            = user32.NewProc("InvalidateRect")
	procFillRect                  = user32.NewProc("FillRect")
	procDrawTextW                 = user32.NewProc("DrawTextW")
	procGetDlgCtrlID              = user32.NewProc("GetDlgCtrlID")
	procAdjustWindowRectEx        = user32.NewProc("AdjustWindowRectEx")

	procCreateFontW            = gdi32.NewProc("CreateFontW")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSetBkColor             = gdi32.NewProc("SetBkColor")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procGetStockObject         = gdi32.NewProc("GetStockObject")
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procCreatePen              = gdi32.NewProc("CreatePen")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procRoundRect              = gdi32.NewProc("RoundRect")
	procEllipse                = gdi32.NewProc("Ellipse")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procBitBlt                 = gdi32.NewProc("BitBlt")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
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

type rect struct {
	Left, Top, Right, Bottom int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type paintStruct struct {
	HDC        uintptr
	FErase     int32
	RcPaint    rect
	FRestore   int32
	FIncUpdate int32
	Rgb        [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rect
	ItemData   uintptr
}

// LaunchProcess starts the standalone settings GUI process (or focuses it if already open).
func LaunchProcess(cfgPath string) error {
	if focusExistingSettingsWindow() {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"-gui"}
	if cfgPath != "" {
		args = append(args, "-config", cfgPath)
	}
	cmd := exec.Command(exe, args...)
	return cmd.Start()
}

// LaunchServiceProcess starts the background tray service process if it is not already running.
func LaunchServiceProcess(cfgPath string) error {
	if findTrayWindow() != 0 {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var args []string
	if cfgPath != "" {
		args = append(args, "-config", cfgPath)
	}
	cmd := exec.Command(exe, args...)
	return cmd.Start()
}

func focusExistingSettingsWindow() bool {
	cls, _ := syscall.UTF16PtrFromString(settingsClassName)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	if hwnd == 0 {
		return false
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForegroundWindow.Call(hwnd)
	return true
}

func findTrayWindow() uintptr {
	cls, _ := syscall.UTF16PtrFromString(tray.TrayWindowClassName)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
	return hwnd
}

type statusKind int

const (
	statusOK statusKind = iota
	statusWarn
	statusErr
)

type settingsState struct {
	cfgPath    string
	baseCfg    config.Config
	autoMgr    autostart.Manager
	hwnd       uintptr
	hFont      uintptr
	hFontBold  uintptr
	hFontTitle uintptr
	hFontSmall uintptr
	hIconBig   uintptr
	hIconSm    uintptr

	cardBrush uintptr
	pageBrush uintptr

	scale func(int) int

	headerH    int
	card1Rect  rect
	card2Rect  rect
	inputRects []rect
	dotRect    rect

	edURL     uintptr
	edUser    uintptr
	edPass    uintptr
	chkPass   uintptr
	edSecret  uintptr
	chkSecret uintptr
	edPoll    uintptr
	chkAuto   uintptr
	btnTest   uintptr
	btnSave   uintptr
	btnClose  uintptr
	lblStatus uintptr

	statusLevel statusKind

	mu         sync.Mutex
	testStatus string
	testLevel  statusKind
}

// RunSettings runs the standalone Chinese Win32 Settings window until closed by the user.
func RunSettings(cfgPath string) error {
	if focusExistingSettingsWindow() {
		return nil
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableDPIAwareness()
	dpi := getSystemDPI()
	scale := func(px int) int {
		return (px*dpi + 48) / 96
	}

	cfg, _, err := config.EnsureConfig(cfgPath)
	if err != nil {
		cfg = config.DefaultConfig()
	}

	st := &settingsState{
		cfgPath: cfgPath,
		baseCfg: cfg,
		autoMgr: autostart.New(cfgPath),
		scale:   scale,
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	st.hIconBig, st.hIconSm = loadAppIcons(hInst)
	if st.hIconBig != 0 {
		defer procDestroyIcon.Call(st.hIconBig)
	}
	if st.hIconSm != 0 && st.hIconSm != st.hIconBig {
		defer procDestroyIcon.Call(st.hIconSm)
	}

	st.hFont = createYaHeiFont(scale(14), fwNormal)
	st.hFontBold = createYaHeiFont(scale(15), fwBold)
	st.hFontTitle = createYaHeiFont(scale(20), fwBold)
	st.hFontSmall = createYaHeiFont(scale(13), fwNormal)
	defer deleteIfNonZero(st.hFont)
	defer deleteIfNonZero(st.hFontBold)
	defer deleteIfNonZero(st.hFontTitle)
	defer deleteIfNonZero(st.hFontSmall)

	st.cardBrush, _, _ = procCreateSolidBrush.Call(colCardBg)
	st.pageBrush, _, _ = procCreateSolidBrush.Call(colPageBg)
	defer deleteIfNonZero(st.cardBrush)
	defer deleteIfNonZero(st.pageBrush)

	className, _ := syscall.UTF16PtrFromString(settingsClassName)
	titlePtr, _ := syscall.UTF16PtrFromString("ClipDav")

	wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		switch uMsg {
		case wmEraseBkgnd:
			return 1
		case wmPaint:
			st.onPaint(hwnd)
			return 0
		case wmCtlColorEdit:
			procSetBkMode.Call(wParam, opaqueBk)
			procSetBkColor.Call(wParam, colCardBg)
			procSetTextColor.Call(wParam, colTextPrimary)
			return st.cardBrush
		case wmCtlColorStatic:
			procSetBkMode.Call(wParam, opaqueBk)
			procSetBkColor.Call(wParam, colCardBg)
			ctrlID, _, _ := procGetDlgCtrlID.Call(lParam)
			if ctrlID == idLblField {
				procSetTextColor.Call(wParam, colTextSecondary)
			} else {
				procSetTextColor.Call(wParam, colTextPrimary)
			}
			return st.cardBrush
		case wmDrawItem:
			st.onDrawItem((*drawItemStruct)(unsafe.Add(nil, lParam)))
			return 1
		case wmAsyncTestDone:
			st.mu.Lock()
			msgText := st.testStatus
			lvl := st.testLevel
			st.mu.Unlock()
			st.setStatus(msgText, lvl)
			procEnableWindow.Call(st.btnTest, 1)
			procInvalidateRect.Call(st.btnTest, 0, 0)
			return 0
		case wmCommand:
			id := int(wParam & 0xFFFF)
			code := int((wParam >> 16) & 0xFFFF)
			if code == bnClicked {
				st.handleClick(id)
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
		HIcon:         st.hIconBig,
		HIconSm:       st.hIconSm,
		HCursor:       hCursor,
		HbrBackground: st.pageBrush,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	clientW := scale(460)
	clientH := scale(572)
	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible)
	adj := rect{0, 0, int32(clientW), int32(clientH)}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&adj)), style, 0, 0)
	winW := int(adj.Right - adj.Left)
	winH := int(adj.Bottom - adj.Top)

	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int(scrW) - winW) / 2
	posY := (int(scrH) - winH) / 2
	if posX < 0 {
		posX = 40
	}
	if posY < 0 {
		posY = 40
	}

	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", err)
	}
	st.hwnd = hwnd
	if st.hIconSm != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, 0, st.hIconSm)
	}
	if st.hIconBig != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, 1, st.hIconBig)
	}

	st.buildControls(hInst, clientW)
	procShowWindow.Call(hwnd, swShow)
	procSetForegroundWindow.Call(hwnd)
	procSetFocus.Call(st.edURL)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m)))
		if handled == 0 {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	return nil
}

func (st *settingsState) buildControls(hInst uintptr, clientW int) {
	s := st.scale
	outerPad := s(16)
	innerPad := s(16)
	cardW := clientW - outerPad*2
	innerW := cardW - innerPad*2
	cardX := outerPad
	innerX := cardX + innerPad

	st.headerH = s(52)

	createCtrl := func(class string, text string, style uintptr, id int, font uintptr, x, y, w, h int) uintptr {
		clsPtr, _ := syscall.UTF16PtrFromString(class)
		txtPtr, _ := syscall.UTF16PtrFromString(text)
		ctl, _, _ := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(clsPtr)),
			uintptr(unsafe.Pointer(txtPtr)),
			uintptr(wsChild|wsVisible)|style,
			uintptr(x), uintptr(y), uintptr(w), uintptr(h),
			st.hwnd,
			uintptr(id),
			hInst,
			0,
		)
		if ctl != 0 && font != 0 {
			procSendMessageW.Call(ctl, wmSetFont, font, 1)
		}
		return ctl
	}

	addInput := func(text string, extraStyle uintptr, id int, x, y, w, boxH int) uintptr {
		st.inputRects = append(st.inputRects, rect{
			Left:   int32(x),
			Top:    int32(y),
			Right:  int32(x + w),
			Bottom: int32(y + boxH),
		})
		padX := s(8)
		padY := s(6)
		return createCtrl("EDIT", text, wsTabStop|esAutoHScroll|extraStyle, id, st.hFont, x+padX, y+padY, w-padX*2, boxH-padY*2)
	}

	// Card 1: 连接设置
	c1Top := st.headerH + s(14)
	y := c1Top + s(14)
	createCtrl("STATIC", "连接设置", ssLeft, idLblSection, st.hFontBold, innerX, y, innerW, s(22))
	y += s(30)

	labelH := s(18)
	boxH := s(30)
	gapSmall := s(4)
	gapField := s(10)

	createCtrl("STATIC", "WebDAV 地址", ssLeft, idLblField, st.hFontSmall, innerX, y, innerW, labelH)
	y += labelH + gapSmall
	st.edURL = addInput(st.baseCfg.WebDAVURL, 0, idEdURL, innerX, y, innerW, boxH)
	y += boxH + gapField

	createCtrl("STATIC", "用户名", ssLeft, idLblField, st.hFontSmall, innerX, y, innerW, labelH)
	y += labelH + gapSmall
	st.edUser = addInput(st.baseCfg.Username, 0, idEdUser, innerX, y, innerW, boxH)
	y += boxH + gapField

	showW := s(54)
	passW := innerW - showW - s(10)

	createCtrl("STATIC", "密码", ssLeft, idLblField, st.hFontSmall, innerX, y, innerW, labelH)
	y += labelH + gapSmall
	st.edPass = addInput(st.baseCfg.Password, esPassword, idEdPass, innerX, y, passW, boxH)
	st.chkPass = createCtrl("BUTTON", "显示", wsTabStop|bsAutoCheckBox, idChkShowPass, st.hFontSmall, innerX+passW+s(10), y+s(4), showW, s(22))
	y += boxH + gapField

	createCtrl("STATIC", "加密口令", ssLeft, idLblField, st.hFontSmall, innerX, y, innerW, labelH)
	y += labelH + gapSmall
	st.edSecret = addInput(st.baseCfg.SecretKey, esPassword, idEdSecret, innerX, y, passW, boxH)
	st.chkSecret = createCtrl("BUTTON", "显示", wsTabStop|bsAutoCheckBox, idChkShowSec, st.hFontSmall, innerX+passW+s(10), y+s(4), showW, s(22))
	y += boxH + gapField

	createCtrl("STATIC", "同步间隔 / 秒", ssLeft, idLblField, st.hFontSmall, innerX, y, s(150), labelH)
	y += labelH + gapSmall
	st.edPoll = addInput(strconv.Itoa(st.baseCfg.PollIntervalSec), esNumber, idEdInterval, innerX, y, s(120), boxH)
	st.chkAuto = createCtrl("BUTTON", "开机自启", wsTabStop|bsAutoCheckBox, idChkAuto, st.hFont, innerX+s(140), y+s(4), innerW-s(140), s(22))
	if on, err := st.autoMgr.IsEnabled(); err == nil && on {
		procSendMessageW.Call(st.chkAuto, bmSetCheck, bstChecked, 0)
	}
	y += boxH + s(16)

	btnGap := s(10)
	halfBtnW := (innerW - btnGap) / 2
	btnH := s(36)
	st.btnTest = createCtrl("BUTTON", "测试连接", wsTabStop|bsOwnerDraw, idBtnTest, st.hFont, innerX, y, halfBtnW, btnH)
	st.btnSave = createCtrl("BUTTON", "保存", wsTabStop|bsOwnerDraw, idBtnSave, st.hFontBold, innerX+halfBtnW+btnGap, y, halfBtnW, btnH)
	y += btnH + s(16)

	st.card1Rect = rect{
		Left:   int32(cardX),
		Top:    int32(c1Top),
		Right:  int32(cardX + cardW),
		Bottom: int32(y),
	}

	// Card 2: 运行状态
	c2Top := y + s(12)
	y2 := c2Top + s(14)
	createCtrl("STATIC", "运行状态", ssLeft, idLblSection, st.hFontBold, innerX, y2, innerW, s(22))
	y2 += s(28)

	dotSize := s(10)
	dotY := y2 + s(5)
	st.dotRect = rect{
		Left:   int32(innerX),
		Top:    int32(dotY),
		Right:  int32(innerX + dotSize),
		Bottom: int32(dotY + dotSize),
	}

	serviceText := "状态：未启动"
	st.statusLevel = statusWarn
	if findTrayWindow() != 0 {
		serviceText = "状态：运行中"
		st.statusLevel = statusOK
	}
	st.lblStatus = createCtrl("STATIC", serviceText, ssLeft, idLblStatus, st.hFont, innerX+dotSize+s(8), y2, innerW-dotSize-s(8), s(22))
	y2 += s(30)

	st.btnClose = createCtrl("BUTTON", "关闭", wsTabStop|bsOwnerDraw, idBtnClose, st.hFont, innerX, y2, innerW, btnH)
	y2 += btnH + s(14)

	st.card2Rect = rect{
		Left:   int32(cardX),
		Top:    int32(c2Top),
		Right:  int32(cardX + cardW),
		Bottom: int32(y2),
	}
}

func (st *settingsState) onPaint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var rc rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)

	memBmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	if memBmp == 0 {
		return
	}
	defer procDeleteObject.Call(memBmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, memBmp)
	defer procSelectObject.Call(memDC, oldBmp)

	// 1. Page background
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&rc)), st.pageBrush)

	// 2. Top #2563EB header bar
	hdrBrush, _, _ := procCreateSolidBrush.Call(colPrimary)
	hdrRc := rect{0, 0, rc.Right, int32(st.headerH)}
	procFillRect.Call(memDC, uintptr(unsafe.Pointer(&hdrRc)), hdrBrush)
	procDeleteObject.Call(hdrBrush)

	procSetBkMode.Call(memDC, transparentBk)
	s := st.scale

	// Header title ("ClipDav")
	oldFont, _, _ := procSelectObject.Call(memDC, st.hFontTitle)
	procSetTextColor.Call(memDC, colWhite)
	titleRc := rect{int32(s(18)), 0, int32(w / 2), int32(st.headerH)}
	titleTxt, _ := syscall.UTF16PtrFromString("ClipDav")
	procDrawTextW.Call(memDC, uintptr(unsafe.Pointer(titleTxt)), ^uintptr(0), uintptr(unsafe.Pointer(&titleRc)), dtVCenter|dtSingleLine)

	// Header device ID right-aligned
	procSelectObject.Call(memDC, st.hFontSmall)
	procSetTextColor.Call(memDC, colHeaderSub)
	devRc := rect{int32(w / 3), 0, int32(w - s(18)), int32(st.headerH)}
	devTxt, _ := syscall.UTF16PtrFromString("设备 ID：" + st.baseCfg.DeviceID)
	procDrawTextW.Call(memDC, uintptr(unsafe.Pointer(devTxt)), ^uintptr(0), uintptr(unsafe.Pointer(&devRc)), dtRight|dtVCenter|dtSingleLine)
	procSelectObject.Call(memDC, oldFont)

	// 3. Cards & input outlines
	cardPen, _, _ := procCreatePen.Call(psSolid, 1, colCardBorder)
	oldPen, _, _ := procSelectObject.Call(memDC, cardPen)
	oldBrush, _, _ := procSelectObject.Call(memDC, st.cardBrush)

	radius := s(12)
	procRoundRect.Call(memDC, uintptr(st.card1Rect.Left), uintptr(st.card1Rect.Top), uintptr(st.card1Rect.Right), uintptr(st.card1Rect.Bottom), uintptr(radius), uintptr(radius))
	procRoundRect.Call(memDC, uintptr(st.card2Rect.Left), uintptr(st.card2Rect.Top), uintptr(st.card2Rect.Right), uintptr(st.card2Rect.Bottom), uintptr(radius), uintptr(radius))

	inputPen, _, _ := procCreatePen.Call(psSolid, 1, colInputBorder)
	procSelectObject.Call(memDC, inputPen)
	inRadius := s(6)
	for _, ir := range st.inputRects {
		procRoundRect.Call(memDC, uintptr(ir.Left), uintptr(ir.Top), uintptr(ir.Right), uintptr(ir.Bottom), uintptr(inRadius), uintptr(inRadius))
	}

	// 4. Status dot in Card 2
	dotCol := colAmber
	switch st.statusLevel {
	case statusOK:
		dotCol = colGreen
	case statusErr:
		dotCol = colRed
	}
	dotBrush, _, _ := procCreateSolidBrush.Call(dotCol)
	dotPen, _, _ := procCreatePen.Call(psSolid, 1, dotCol)
	procSelectObject.Call(memDC, dotBrush)
	procSelectObject.Call(memDC, dotPen)
	procEllipse.Call(memDC, uintptr(st.dotRect.Left), uintptr(st.dotRect.Top), uintptr(st.dotRect.Right), uintptr(st.dotRect.Bottom))

	procSelectObject.Call(memDC, oldPen)
	procSelectObject.Call(memDC, oldBrush)
	procDeleteObject.Call(cardPen)
	procDeleteObject.Call(inputPen)
	procDeleteObject.Call(dotBrush)
	procDeleteObject.Call(dotPen)

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, 0x00CC0020) // SRCCOPY
}

func (st *settingsState) onDrawItem(dis *drawItemStruct) {
	if dis == nil || dis.HDC == 0 {
		return
	}
	dc := dis.HDC
	rc := dis.RcItem
	pressed := (dis.ItemState & odsSelected) != 0
	disabled := (dis.ItemState & odsDisabled) != 0
	isPrimary := dis.CtlID == idBtnSave

	// Fill corners cleanly with card background
	procFillRect.Call(dc, uintptr(unsafe.Pointer(&rc)), st.cardBrush)

	bgCol := colCardBg
	borderCol := colInputBorder
	txtCol := colTextPrimary
	if isPrimary {
		bgCol = colPrimary
		borderCol = colPrimary
		txtCol = colWhite
		if pressed {
			bgCol = colPrimaryDark
			borderCol = colPrimaryDark
		}
	} else {
		if pressed {
			bgCol = colPageBg
		}
		if disabled {
			txtCol = colTextDisabled
		}
	}

	brush, _, _ := procCreateSolidBrush.Call(bgCol)
	pen, _, _ := procCreatePen.Call(psSolid, 1, borderCol)
	oldBrush, _, _ := procSelectObject.Call(dc, brush)
	oldPen, _, _ := procSelectObject.Call(dc, pen)

	r := st.scale(8)
	procRoundRect.Call(dc, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom), uintptr(r), uintptr(r))

	procSelectObject.Call(dc, oldBrush)
	procSelectObject.Call(dc, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)

	font := st.hFont
	if isPrimary {
		font = st.hFontBold
	}
	oldFont, _, _ := procSelectObject.Call(dc, font)
	procSetBkMode.Call(dc, transparentBk)
	procSetTextColor.Call(dc, txtCol)

	label := getWindowText(dis.HwndItem)
	txtPtr, _ := syscall.UTF16PtrFromString(label)
	procDrawTextW.Call(dc, uintptr(unsafe.Pointer(txtPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
	procSelectObject.Call(dc, oldFont)
}

func (st *settingsState) setStatus(text string, level statusKind) {
	st.statusLevel = level
	setWindowText(st.lblStatus, text)
	procInvalidateRect.Call(st.hwnd, uintptr(unsafe.Pointer(&st.dotRect)), 0)
}

func (st *settingsState) collectConfig() (config.Config, error) {
	rawURL := strings.TrimSpace(getWindowText(st.edURL))
	if rawURL == "" {
		return config.Config{}, fmt.Errorf("请填写 WebDAV 地址")
	}
	pollStr := strings.TrimSpace(getWindowText(st.edPoll))
	pollSec, err := strconv.Atoi(pollStr)
	if err != nil || pollSec < 1 {
		return config.Config{}, fmt.Errorf("同步间隔需大于 0")
	}
	cfg := st.baseCfg
	cfg.WebDAVURL = rawURL
	cfg.Username = strings.TrimSpace(getWindowText(st.edUser))
	cfg.Password = getWindowText(st.edPass)
	cfg.SecretKey = getWindowText(st.edSecret)
	cfg.PollIntervalSec = pollSec
	cfg.Normalize()
	if _, err := cfg.ResolveEndpointURL(); err != nil {
		return config.Config{}, fmt.Errorf("WebDAV 地址无效")
	}
	return cfg, nil
}

func (st *settingsState) handleClick(id int) {
	switch id {
	case idChkShowPass:
		togglePasswordMask(st.edPass, st.chkPass)
	case idChkShowSec:
		togglePasswordMask(st.edSecret, st.chkSecret)
	case idBtnTest:
		cfg, err := st.collectConfig()
		if err != nil {
			st.setStatus(err.Error(), statusErr)
			return
		}
		endpoint, err := cfg.ResolveEndpointURL()
		if err != nil {
			st.setStatus(err.Error(), statusErr)
			return
		}
		procEnableWindow.Call(st.btnTest, 0)
		procInvalidateRect.Call(st.btnTest, 0, 0)
		st.setStatus("测试中...", statusWarn)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.TimeoutSec)*time.Second)
			defer cancel()
			client := webdav.NewClient(endpoint, cfg.Username, cfg.Password, time.Duration(cfg.TimeoutSec)*time.Second)
			err := client.TestConnection(ctx)
			st.mu.Lock()
			if err != nil {
				st.testStatus = "连接失败：" + err.Error()
				st.testLevel = statusErr
			} else {
				st.testStatus = "连接成功"
				st.testLevel = statusOK
			}
			st.mu.Unlock()
			procPostMessageW.Call(st.hwnd, wmAsyncTestDone, 0, 0)
		}()
	case idBtnSave:
		cfg, err := st.collectConfig()
		if err != nil {
			st.setStatus(err.Error(), statusErr)
			return
		}
		if err := config.Save(st.cfgPath, cfg); err != nil {
			st.setStatus("保存失败："+err.Error(), statusErr)
			return
		}
		st.baseCfg = cfg

		autoChecked := isChecked(st.chkAuto)
		if autoChecked {
			_ = st.autoMgr.Enable()
		} else {
			_ = st.autoMgr.Disable()
		}

		if trayHwnd := findTrayWindow(); trayHwnd != 0 {
			procPostMessageW.Call(trayHwnd, tray.WMReloadConfig, 0, 0)
			st.setStatus("已保存", statusOK)
		} else if err := LaunchServiceProcess(st.cfgPath); err != nil {
			st.setStatus("已保存，启动失败："+err.Error(), statusErr)
		} else {
			st.setStatus("已保存，服务已启动", statusOK)
		}
	case idBtnClose, idCancel:
		procPostMessageW.Call(st.hwnd, wmClose, 0, 0)
	}
}

func togglePasswordMask(editHwnd, chkHwnd uintptr) {
	if isChecked(chkHwnd) {
		procSendMessageW.Call(editHwnd, emSetPasswordChar, 0, 0)
	} else {
		procSendMessageW.Call(editHwnd, emSetPasswordChar, uintptr('*'), 0)
	}
	procSetFocus.Call(editHwnd)
}

func isChecked(hwnd uintptr) bool {
	r, _, _ := procSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return r == bstChecked
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, int(length)+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func setWindowText(hwnd uintptr, text string) {
	p, _ := syscall.UTF16PtrFromString(text)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(p)))
}

func createYaHeiFont(height int, weight int) uintptr {
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	h, _, _ := procCreateFontW.Call(
		uintptr(int32(-height)),
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		defaultCharset,
		0, 0, clearTypeQual, 0,
		uintptr(unsafe.Pointer(face)),
	)
	return h
}

func deleteIfNonZero(h uintptr) {
	if h != 0 {
		procDeleteObject.Call(h)
	}
}

func enableDPIAwareness() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		r, _, _ := procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
		if r != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

func getSystemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		dpi, _, _ := procGetDpiForSystem.Call()
		if dpi >= 96 {
			return int(dpi)
		}
	}
	return 96
}

func loadAppIcons(hInst uintptr) (big, small uintptr) {
	if hInst != 0 && procLoadImageW.Find() == nil {
		cxBig, _, _ := procGetSystemMetrics.Call(smCxIcon)
		cyBig, _, _ := procGetSystemMetrics.Call(smCyIcon)
		cxSm, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
		cySm, _, _ := procGetSystemMetrics.Call(smCySmIcon)
		big, _, _ = procLoadImageW.Call(hInst, 1, imageIcon, cxBig, cyBig, lrDefaultColor)
		small, _, _ = procLoadImageW.Call(hInst, 1, imageIcon, cxSm, cySm, lrDefaultColor)
	}
	if big == 0 || small == 0 {
		fallback := createRuntimeIcon()
		if big == 0 {
			big = fallback
		}
		if small == 0 {
			small = fallback
		}
	}
	return big, small
}

func createRuntimeIcon() uintptr {
	pngBytes, err := tray.RenderPNG(syncer.StateConnected)
	if err != nil || len(pngBytes) == 0 {
		return 0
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
	return hIcon
}
