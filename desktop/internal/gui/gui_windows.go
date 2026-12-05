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

	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsBorder       = 0x00800000
	wsExClientEdge = 0x00000200

	esAutoHScroll = 0x0080
	esPassword    = 0x0020
	esNumber      = 0x2000

	bsPushButton    = 0x00000000
	bsDefPushButton = 0x00000001
	bsAutoCheckBox  = 0x00000003
	ssLeft          = 0x00000000

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1

	emSetPasswordChar = 0x00CC

	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmCtlColorStatic = 0x0138
	wmApp            = 0x8000
	wmAsyncTestDone  = wmApp + 10

	bnClicked = 0
	swRestore = 9
	swShow    = 5

	smCxScreen = 0
	smCyScreen = 1

	colorWindow    = 5
	whiteBrush     = 0
	transparentBk  = 1
	defaultCharset = 1
	clearTypeQual  = 5
	fwNormal       = 400
	idcArrow       = 32512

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
	procCreateIconFromResEx       = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon               = user32.NewProc("DestroyIcon")

	procCreateFontW    = gdi32.NewProc("CreateFontW")
	procDeleteObject   = gdi32.NewProc("DeleteObject")
	procSetBkMode      = gdi32.NewProc("SetBkMode")
	procGetStockObject = gdi32.NewProc("GetStockObject")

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

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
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

type settingsState struct {
	cfgPath   string
	baseCfg   config.Config
	autoMgr   autostart.Manager
	hwnd      uintptr
	hFont     uintptr
	hIcon     uintptr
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
	lblStatus uintptr

	mu         sync.Mutex
	testStatus string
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
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	st.hIcon = loadAppIcon()
	if st.hIcon != 0 {
		defer procDestroyIcon.Call(st.hIcon)
	}

	fontFace, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	st.hFont, _, _ = procCreateFontW.Call(
		uintptr(int32(-scale(15))),
		0, 0, 0,
		fwNormal,
		0, 0, 0,
		defaultCharset,
		0, 0, clearTypeQual, 0,
		uintptr(unsafe.Pointer(fontFace)),
	)
	if st.hFont != 0 {
		defer procDeleteObject.Call(st.hFont)
	}

	className, _ := syscall.UTF16PtrFromString(settingsClassName)
	titlePtr, _ := syscall.UTF16PtrFromString("ClipDav 设置")

	wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		switch uMsg {
		case wmCtlColorStatic:
			procSetBkMode.Call(wParam, transparentBk)
			brush, _, _ := procGetStockObject.Call(whiteBrush)
			return brush
		case wmAsyncTestDone:
			st.mu.Lock()
			msgText := st.testStatus
			st.mu.Unlock()
			setWindowText(st.lblStatus, msgText)
			procEnableWindow.Call(st.btnTest, 1)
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
		HIcon:         st.hIcon,
		HIconSm:       st.hIcon,
		HCursor:       hCursor,
		HbrBackground: uintptr(colorWindow + 1),
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winW := scale(500)
	winH := scale(510)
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

	style := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible)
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
	if st.hIcon != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, 0, st.hIcon)
		procSendMessageW.Call(hwnd, wmSetIcon, 1, st.hIcon)
	}

	st.buildControls(hInst, scale)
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

func (st *settingsState) buildControls(hInst uintptr, scale func(int) int) {
	pad := scale(20)
	fullW := scale(444)
	labelH := scale(20)
	editH := scale(28)
	gapSmall := scale(4)
	gapField := scale(10)
	y := scale(16)

	createCtrl := func(exStyle uintptr, class string, text string, style uintptr, id int, x, cy, w, h int) uintptr {
		clsPtr, _ := syscall.UTF16PtrFromString(class)
		txtPtr, _ := syscall.UTF16PtrFromString(text)
		ctl, _, _ := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(clsPtr)),
			uintptr(unsafe.Pointer(txtPtr)),
			uintptr(wsChild|wsVisible)|style,
			uintptr(x), uintptr(cy), uintptr(w), uintptr(h),
			st.hwnd,
			uintptr(id),
			hInst,
			0,
		)
		if ctl != 0 && st.hFont != 0 {
			procSendMessageW.Call(ctl, wmSetFont, st.hFont, 1)
		}
		return ctl
	}

	createCtrl(0, "STATIC", "设备标识: "+st.baseCfg.DeviceID+"    （只同步最新一条纯文本）", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapField

	createCtrl(0, "STATIC", "WebDAV 地址（如 https://dav.jianguoyun.com/dav/ClipDav/）", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapSmall
	st.edURL = createCtrl(wsExClientEdge, "EDIT", st.baseCfg.WebDAVURL, wsBorder|wsTabStop|esAutoHScroll, idEdURL, pad, y, fullW, editH)
	y += editH + gapField

	createCtrl(0, "STATIC", "用户名", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapSmall
	st.edUser = createCtrl(wsExClientEdge, "EDIT", st.baseCfg.Username, wsBorder|wsTabStop|esAutoHScroll, idEdUser, pad, y, fullW, editH)
	y += editH + gapField

	showW := scale(64)
	passW := fullW - showW - scale(8)

	createCtrl(0, "STATIC", "密码 / 应用密码", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapSmall
	st.edPass = createCtrl(wsExClientEdge, "EDIT", st.baseCfg.Password, wsBorder|wsTabStop|esAutoHScroll|esPassword, idEdPass, pad, y, passW, editH)
	st.chkPass = createCtrl(0, "BUTTON", "显示", wsTabStop|bsAutoCheckBox, idChkShowPass, pad+passW+scale(8), y+scale(3), showW, scale(22))
	y += editH + gapField

	createCtrl(0, "STATIC", "端到端加密口令（可留空，建议与安卓/Linux 端一致）", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapSmall
	st.edSecret = createCtrl(wsExClientEdge, "EDIT", st.baseCfg.SecretKey, wsBorder|wsTabStop|esAutoHScroll|esPassword, idEdSecret, pad, y, passW, editH)
	st.chkSecret = createCtrl(0, "BUTTON", "显示", wsTabStop|bsAutoCheckBox, idChkShowSec, pad+passW+scale(8), y+scale(3), showW, scale(22))
	y += editH + gapField

	createCtrl(0, "STATIC", "轮询间隔（秒，坚果云免费版建议 >= 5）", ssLeft, 0, pad, y, fullW, labelH)
	y += labelH + gapSmall
	st.edPoll = createCtrl(wsExClientEdge, "EDIT", strconv.Itoa(st.baseCfg.PollIntervalSec), wsBorder|wsTabStop|esNumber, idEdInterval, pad, y, scale(120), editH)
	st.chkAuto = createCtrl(0, "BUTTON", "开机自动启动后台同步服务", wsTabStop|bsAutoCheckBox, idChkAuto, pad+scale(140), y+scale(3), fullW-scale(140), scale(22))
	if on, err := st.autoMgr.IsEnabled(); err == nil && on {
		procSendMessageW.Call(st.chkAuto, bmSetCheck, bstChecked, 0)
	}
	y += editH + scale(16)

	btnW := scale(138)
	btnGap := scale(15)
	btnH := scale(34)
	st.btnTest = createCtrl(0, "BUTTON", "测试连接", wsTabStop|bsPushButton, idBtnTest, pad, y, btnW, btnH)
	st.btnSave = createCtrl(0, "BUTTON", "保存并应用", wsTabStop|bsDefPushButton, idBtnSave, pad+btnW+btnGap, y, btnW, btnH)
	createCtrl(0, "BUTTON", "关闭窗口", wsTabStop|bsPushButton, idBtnClose, pad+2*(btnW+btnGap), y, btnW, btnH)
	y += btnH + scale(12)

	serviceState := "后台托盘服务: 未启动（点击「保存并应用」将自动启动）"
	if findTrayWindow() != 0 {
		serviceState = "后台托盘服务: 正在低内存运行"
	}
	st.lblStatus = createCtrl(0, "STATIC", serviceState, ssLeft, idLblStatus, pad, y, fullW, scale(22))
	y += scale(24)

	createCtrl(0, "STATIC", "提示：关闭本窗口会完全释放界面内存，后台同步服务仍在系统托盘运行。", ssLeft, 0, pad, y, fullW, scale(20))
}

func (st *settingsState) collectConfig() (config.Config, error) {
	rawURL := strings.TrimSpace(getWindowText(st.edURL))
	if rawURL == "" {
		return config.Config{}, fmt.Errorf("请先填写 WebDAV 地址")
	}
	pollStr := strings.TrimSpace(getWindowText(st.edPoll))
	pollSec, err := strconv.Atoi(pollStr)
	if err != nil || pollSec < 1 {
		return config.Config{}, fmt.Errorf("轮询间隔必须是 >= 1 的整数")
	}
	cfg := st.baseCfg
	cfg.WebDAVURL = rawURL
	cfg.Username = strings.TrimSpace(getWindowText(st.edUser))
	cfg.Password = getWindowText(st.edPass)
	cfg.SecretKey = getWindowText(st.edSecret)
	cfg.PollIntervalSec = pollSec
	cfg.Normalize()
	if _, err := cfg.ResolveEndpointURL(); err != nil {
		return config.Config{}, fmt.Errorf("WebDAV 地址格式无效（需以 http:// 或 https:// 开头）")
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
			setWindowText(st.lblStatus, "校验失败: "+err.Error())
			return
		}
		endpoint, err := cfg.ResolveEndpointURL()
		if err != nil {
			setWindowText(st.lblStatus, "地址错误: "+err.Error())
			return
		}
		procEnableWindow.Call(st.btnTest, 0)
		setWindowText(st.lblStatus, "正在测试 WebDAV 连接...")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.TimeoutSec)*time.Second)
			defer cancel()
			client := webdav.NewClient(endpoint, cfg.Username, cfg.Password, time.Duration(cfg.TimeoutSec)*time.Second)
			err := client.TestConnection(ctx)
			st.mu.Lock()
			if err != nil {
				st.testStatus = "连接失败: " + err.Error()
			} else {
				st.testStatus = "连接成功！WebDAV 配置可用"
			}
			st.mu.Unlock()
			procPostMessageW.Call(st.hwnd, wmAsyncTestDone, 0, 0)
		}()
	case idBtnSave:
		cfg, err := st.collectConfig()
		if err != nil {
			setWindowText(st.lblStatus, "保存失败: "+err.Error())
			return
		}
		if err := config.Save(st.cfgPath, cfg); err != nil {
			setWindowText(st.lblStatus, "写入配置失败: "+err.Error())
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
			setWindowText(st.lblStatus, "已保存配置，后台服务已热重载！")
		} else if err := LaunchServiceProcess(st.cfgPath); err != nil {
			setWindowText(st.lblStatus, "已保存配置，但启动后台服务失败: "+err.Error())
		} else {
			setWindowText(st.lblStatus, "已保存配置，并已启动后台托盘服务！")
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

func enableDPIAwareness() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == (HANDLE)-4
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

func loadAppIcon() uintptr {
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
