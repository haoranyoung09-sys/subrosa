//go:build windows

package launcher

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	csHRedraw          = 0x0002
	csVRedraw          = 0x0001
	wsOverlappedWindow = 0x00CF0000
	wsExDlgModalFrame  = 0x00000001
	swShow             = 5
	wtaNonClient       = 1
	wtncaNoDrawCaption = 0x00000001
	wtncaNoDrawIcon    = 0x00000002
	idcArrow           = 32512
	smCxScreen         = 0
	smCyScreen         = 1
	smCxIcon           = 11
	smCxSmIcon         = 49
	wmDestroy          = 0x0002
	wmMove             = 0x0003
	wmSize             = 0x0005
	wmSetFocus         = 0x0007
	wmClose            = 0x0010
	wmGetMinMaxInfo    = 0x0024
	wmSetIcon          = 0x0080
	wmMoving           = 0x0216
	wmDpiChanged       = 0x02E0
	iconSmall          = 0
	iconBig            = 1
	eNoInterface       = 0x80004002
	coinitApartment    = 0x2
	gptrAlloc          = 0x0040
	dwmwaDarkMode      = 20
	dwmwaBorderColor   = 34
	dwmwaCaptionColor  = 35
	dwmwaTextColor     = 36
	wv2MoveFocusProg   = 0
	defaultLogicalW    = 860
	defaultLogicalH    = 720
	minLogicalW        = 420
	minLogicalH        = 520
)

var (
	procRtlMoveMemory       = kernel32DLL.NewProc("RtlMoveMemory")
	procGetModuleHandleW    = kernel32DLL.NewProc("GetModuleHandleW")
	procGlobalAlloc         = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalFree          = kernel32DLL.NewProc("GlobalFree")
	procRegisterClassExW    = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32DLL.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32DLL.NewProc("DefWindowProcW")
	procDestroyWindow       = user32DLL.NewProc("DestroyWindow")
	procShowWindow          = user32DLL.NewProc("ShowWindow")
	procUpdateWindow        = user32DLL.NewProc("UpdateWindow")
	procGetMessageW         = user32DLL.NewProc("GetMessageW")
	procTranslateMessage    = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW    = user32DLL.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32DLL.NewProc("PostQuitMessage")
	procGetClientRect       = user32DLL.NewProc("GetClientRect")
	procGetSystemMetrics    = user32DLL.NewProc("GetSystemMetrics")
	procLoadCursorW         = user32DLL.NewProc("LoadCursorW")
	procSendMessageW        = user32DLL.NewProc("SendMessageW")
	procCreateIconFromResEx = user32DLL.NewProc("CreateIconFromResourceEx")
	procDestroyIcon         = user32DLL.NewProc("DestroyIcon")
	procSetDpiAwareCtx      = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem     = user32DLL.NewProc("GetDpiForSystem")
	gdi32DLL                = syscall.NewLazyDLL("gdi32.dll")
	procCreateSolidBrush    = gdi32DLL.NewProc("CreateSolidBrush")
	procDeleteObject        = gdi32DLL.NewProc("DeleteObject")
	ole32DLL                = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx      = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32DLL.NewProc("CoUninitialize")
	shell32DLL              = syscall.NewLazyDLL("shell32.dll")
	procSetAppUserModelID   = shell32DLL.NewProc("SetCurrentProcessExplicitAppUserModelID")
	dwmapiDLL               = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttr    = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	uxthemeDLL              = syscall.NewLazyDLL("uxtheme.dll")
	procSetWinThemeAttr     = uxthemeDLL.NewProc("SetWindowThemeAttribute")
)

type wtaOptions struct {
	DwFlags uint32
	DwMask  uint32
}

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

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	_pad1   uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
	_pad2   uint32
}

type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

// WindowConfig describes a standalone native WebView2 desktop window.
type WindowConfig struct {
	Title      string
	AppURL     string
	DataDir    string
	WebViewDLL string
	IconICO    []byte
}

type nativeWebViewHost struct {
	hwnd        uintptr
	env         uintptr
	controller  uintptr
	webview     uintptr
	appURL      string
	dpiScale    float64
	initErr     error
	envHandler  uintptr
	envVtbl     uintptr
	ctrlHandler uintptr
	ctrlVtbl    uintptr
}

var activeHost *nativeWebViewHost

// RunNativeWindow creates a standalone Win32 desktop window embedding Microsoft Edge WebView2
// and runs its native message loop until the user closes the window.
func RunNativeWindow(cfg WindowConfig) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// Sharp HiDPI rendering on 125%-200% Windows displays (best-effort on older Win10).
	if procSetDpiAwareCtx.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
		_, _, _ = procSetDpiAwareCtx.Call(^uintptr(3))
	}

	// Give Subrosa its own Windows taskbar identity & icon (never grouped under Edge).
	if procSetAppUserModelID.Find() == nil {
		if appID, err := syscall.UTF16PtrFromString("Subrosa.Desktop"); err == nil {
			_, _, _ = procSetAppUserModelID.Call(uintptr(unsafe.Pointer(appID)))
		}
	}

	// Ensure embedded WebView2 bypasses system/VPN proxies for local loopback relay.
	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--no-proxy-server")

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartment)
	if int32(hr) < 0 && uint32(hr) != 0x80010106 { // RPC_E_CHANGED_MODE is acceptable
		return fmt.Errorf("CoInitializeEx failed: 0x%08x", uint32(hr))
	}
	defer procCoUninitialize.Call()

	wv2DLL := syscall.NewLazyDLL(cfg.WebViewDLL)
	procCreateEnv := wv2DLL.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := procCreateEnv.Find(); err != nil {
		return fmt.Errorf("load WebView2 runtime %s: %w", cfg.WebViewDLL, err)
	}

	dpiScale := 1.0
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi >= 96 {
			dpiScale = float64(dpi) / 96.0
		}
	}

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)
	// Match Scheme A #F5F5F5 background immediately so the window never flashes white/black while loading.
	bgBrush, _, _ := procCreateSolidBrush.Call(0x00F5F5F5)
	if bgBrush != 0 {
		defer procDeleteObject.Call(bgBrush)
	}

	bigIconSz := 48
	if v, _, _ := procGetSystemMetrics.Call(smCxIcon); v >= 32 {
		bigIconSz = int(v)
	}
	bigIcon := createHIconFromICO(cfg.IconICO, bigIconSz)
	if bigIcon != 0 {
		defer procDestroyIcon.Call(bigIcon)
	}

	className, err := syscall.UTF16PtrFromString("SubrosaDesktopWindow")
	if err != nil {
		return err
	}
	titlePtr, err := syscall.UTF16PtrFromString(cfg.Title)
	if err != nil {
		return err
	}

	host := &nativeWebViewHost{
		appURL:   cfg.AppURL,
		dpiScale: dpiScale,
	}
	activeHost = host
	defer func() {
		host.releaseCOM()
		host.freeHandlers()
		activeHost = nil
	}()

	wndProcCB := syscall.NewCallback(subrosaWndProc)
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         csHRedraw | csVRedraw,
		LpfnWndProc:   wndProcCB,
		HInstance:     hInstance,
		HIcon:         0,
		HCursor:       hCursor,
		HbrBackground: bgBrush,
		LpszClassName: className,
		HIconSm:       0,
	}
	atom, _, regErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW failed: %w", regErr)
	}

	winW := int32(float64(defaultLogicalW) * dpiScale)
	winH := int32(float64(defaultLogicalH) * dpiScale)
	scrW, _, _ := procGetSystemMetrics.Call(smCxScreen)
	scrH, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int32(scrW) - winW) / 2
	posY := (int32(scrH) - winH) / 2
	if posX < 20 {
		posX = 20
	}
	if posY < 20 {
		posY = 20
	}

	hwnd, _, createErr := procCreateWindowExW.Call(
		wsExDlgModalFrame,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsOverlappedWindow,
		uintptr(posX),
		uintptr(posY),
		uintptr(winW),
		uintptr(winH),
		0,
		0,
		hInstance,
		0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", createErr)
	}
	host.hwnd = hwnd

	// Keep the monochrome icon & "Subrosa" title on the taskbar / Alt+Tab while keeping the titlebar completely blank.
	if bigIcon != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
	}
	_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, 0)
	hideTitleBarChrome(hwnd)
	applyLightTitleBar(hwnd)

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)

	if err := host.allocHandlers(); err != nil {
		_, _, _ = procDestroyWindow.Call(hwnd)
		return err
	}

	dataDirUTF16, err := syscall.UTF16PtrFromString(cfg.DataDir)
	if err != nil {
		_, _, _ = procDestroyWindow.Call(hwnd)
		return err
	}

	// CreateWebViewEnvironmentWithOptionsInternal(checkRunningInstance=true, runtimeType=0(Installed), userDataFolder, options=nil, handler)
	envHR, _, _ := procCreateEnv.Call(
		1,
		0,
		uintptr(unsafe.Pointer(dataDirUTF16)),
		0,
		host.envHandler,
	)
	if int32(envHR) < 0 {
		_, _, _ = procDestroyWindow.Call(hwnd)
		return fmt.Errorf("CreateWebViewEnvironmentWithOptionsInternal failed: 0x%08x", uint32(envHR))
	}

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	return host.initErr
}

func (h *nativeWebViewHost) allocHandlers() error {
	var err error
	h.envHandler, h.envVtbl, err = allocCOMHandler(syscall.NewCallback(envCompletedInvoke))
	if err != nil {
		return err
	}
	h.ctrlHandler, h.ctrlVtbl, err = allocCOMHandler(syscall.NewCallback(ctrlCompletedInvoke))
	if err != nil {
		return err
	}
	return nil
}

func (h *nativeWebViewHost) freeHandlers() {
	for _, ptr := range []uintptr{h.envHandler, h.envVtbl, h.ctrlHandler, h.ctrlVtbl} {
		if ptr != 0 {
			_, _, _ = procGlobalFree.Call(ptr)
		}
	}
	h.envHandler, h.envVtbl, h.ctrlHandler, h.ctrlVtbl = 0, 0, 0, 0
}

func (h *nativeWebViewHost) resizeWebView() {
	if h.controller == 0 || h.hwnd == 0 {
		return
	}
	var rc winRect
	_, _, _ = procGetClientRect.Call(h.hwnd, uintptr(unsafe.Pointer(&rc)))
	// ICoreWebView2Controller::put_Bounds (slot 6); on Win64 amd64, 16-byte RECT is passed by hidden pointer.
	_, _, _ = syscall.SyscallN(comSlot(h.controller, 6), h.controller, uintptr(unsafe.Pointer(&rc)))
}

func (h *nativeWebViewHost) releaseCOM() {
	if h.controller != 0 {
		// ICoreWebView2Controller::Close (slot 24) releases browser subprocesses & DataDir handles promptly.
		_, _, _ = syscall.SyscallN(comSlot(h.controller, 24), h.controller)
	}
	if h.webview != 0 {
		_, _, _ = syscall.SyscallN(comSlot(h.webview, 2), h.webview) // Release
		h.webview = 0
	}
	if h.controller != 0 {
		_, _, _ = syscall.SyscallN(comSlot(h.controller, 2), h.controller) // Release
		h.controller = 0
	}
	if h.env != 0 {
		_, _, _ = syscall.SyscallN(comSlot(h.env, 2), h.env) // Release
		h.env = 0
	}
}

func subrosaWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	h := activeHost
	switch msg {
	case wmSize, wmDpiChanged:
		if h != nil {
			h.resizeWebView()
		}
		return 0
	case wmMove, wmMoving:
		if h != nil && h.controller != 0 {
			// ICoreWebView2Controller::NotifyParentWindowPositionChanged (slot 23)
			_, _, _ = syscall.SyscallN(comSlot(h.controller, 23), h.controller)
		}
	case wmSetFocus:
		if h != nil && h.controller != 0 {
			// ICoreWebView2Controller::MoveFocus (slot 12)
			_, _, _ = syscall.SyscallN(comSlot(h.controller, 12), h.controller, wv2MoveFocusProg)
		}
		return 0
	case wmGetMinMaxInfo:
		if h != nil && lParam != 0 {
			var mmi minMaxInfo
			_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&mmi)), lParam, unsafe.Sizeof(mmi))
			mmi.PtMinTrackSize.X = int32(float64(minLogicalW) * h.dpiScale)
			mmi.PtMinTrackSize.Y = int32(float64(minLogicalH) * h.dpiScale)
			_, _, _ = procRtlMoveMemory.Call(lParam, uintptr(unsafe.Pointer(&mmi)), unsafe.Sizeof(mmi))
			return 0
		}
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		if h != nil {
			h.releaseCOM()
		}
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func envCompletedInvoke(_ uintptr, hr uintptr, createdEnv uintptr) uintptr {
	h := activeHost
	if h == nil {
		return 0
	}
	if int32(hr) < 0 || createdEnv == 0 {
		h.initErr = fmt.Errorf("WebView2 环境初始化失败 (0x%08x)", uint32(hr))
		_, _, _ = procDestroyWindow.Call(h.hwnd)
		return 0
	}
	h.env = createdEnv
	_, _, _ = syscall.SyscallN(comSlot(createdEnv, 1), createdEnv) // AddRef

	// ICoreWebView2Environment::CreateCoreWebView2Controller (slot 3)
	cHR, _, _ := syscall.SyscallN(comSlot(createdEnv, 3), createdEnv, h.hwnd, h.ctrlHandler)
	if int32(cHR) < 0 {
		h.initErr = fmt.Errorf("创建 WebView2 窗口控制器失败 (0x%08x)", uint32(cHR))
		_, _, _ = procDestroyWindow.Call(h.hwnd)
	}
	return 0
}

func ctrlCompletedInvoke(_ uintptr, hr uintptr, createdCtrl uintptr) uintptr {
	h := activeHost
	if h == nil {
		return 0
	}
	if int32(hr) < 0 || createdCtrl == 0 {
		h.initErr = fmt.Errorf("WebView2 控制器初始化失败 (0x%08x)", uint32(hr))
		_, _, _ = procDestroyWindow.Call(h.hwnd)
		return 0
	}
	h.controller = createdCtrl
	_, _, _ = syscall.SyscallN(comSlot(createdCtrl, 1), createdCtrl) // AddRef

	// ICoreWebView2Controller::get_CoreWebView2 (slot 25)
	var webview uintptr
	wvHR, _, _ := syscall.SyscallN(comSlot(createdCtrl, 25), createdCtrl, uintptr(unsafe.Pointer(&webview)))
	if int32(wvHR) < 0 || webview == 0 {
		h.initErr = fmt.Errorf("获取 WebView2 实例失败 (0x%08x)", uint32(wvHR))
		_, _, _ = procDestroyWindow.Call(h.hwnd)
		return 0
	}
	h.webview = webview

	// Configure pure standalone desktop feel (hide URL status bar, browser context menu, DevTools, zoom).
	var settings uintptr
	if sHR, _, _ := syscall.SyscallN(comSlot(webview, 3), webview, uintptr(unsafe.Pointer(&settings))); int32(sHR) >= 0 && settings != 0 {
		_, _, _ = syscall.SyscallN(comSlot(settings, 10), settings, 0) // put_IsStatusBarEnabled(false)
		_, _, _ = syscall.SyscallN(comSlot(settings, 12), settings, 0) // put_AreDevToolsEnabled(false)
		_, _, _ = syscall.SyscallN(comSlot(settings, 14), settings, 0) // put_AreDefaultContextMenusEnabled(false)
		_, _, _ = syscall.SyscallN(comSlot(settings, 18), settings, 0) // put_IsZoomControlEnabled(false)
		_, _, _ = syscall.SyscallN(comSlot(settings, 2), settings)     // Release
	}

	h.resizeWebView()
	_, _, _ = syscall.SyscallN(comSlot(createdCtrl, 4), createdCtrl, 1)                 // put_IsVisible(true)
	_, _, _ = syscall.SyscallN(comSlot(createdCtrl, 12), createdCtrl, wv2MoveFocusProg) // MoveFocus

	urlPtr, err := syscall.UTF16PtrFromString(h.appURL)
	if err != nil {
		h.initErr = err
		_, _, _ = procDestroyWindow.Call(h.hwnd)
		return 0
	}
	// ICoreWebView2::Navigate (slot 5)
	_, _, _ = syscall.SyscallN(comSlot(webview, 5), webview, uintptr(unsafe.Pointer(urlPtr)))
	return 0
}

var (
	// Standard Windows COM IIDs (little-endian 16-byte GUID layout)
	iidIUnknown = [16]byte{
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46,
	}
	// ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler {4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}
	iidEnvCompleted = [16]byte{
		0x89, 0x33, 0x8A, 0x4E, 0xD8, 0xC9, 0xD2, 0x4B,
		0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D,
	}
	// ICoreWebView2CreateCoreWebView2ControllerCompletedHandler {6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}
	iidCtrlCompleted = [16]byte{
		0xF3, 0x19, 0x48, 0x6C, 0xB7, 0xC9, 0x60, 0x42,
		0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C,
	}
)

func comQueryInterface(this, riid, ppv uintptr) uintptr {
	if ppv == 0 || riid == 0 {
		return eNoInterface
	}
	var got [16]byte
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&got[0])), riid, 16)
	if got == iidIUnknown || got == iidEnvCompleted || got == iidCtrlCompleted {
		writeUintptr(ppv, this)
		return 0 // S_OK
	}
	writeUintptr(ppv, 0)
	return eNoInterface
}

func comAddRef(_ uintptr) uintptr  { return 1 }
func comRelease(_ uintptr) uintptr { return 1 }

var (
	cbQI      = syscall.NewCallback(comQueryInterface)
	cbAddRef  = syscall.NewCallback(comAddRef)
	cbRelease = syscall.NewCallback(comRelease)
)

func allocCOMHandler(invokeCB uintptr) (obj uintptr, vtbl uintptr, err error) {
	ptrSize := unsafe.Sizeof(uintptr(0))
	vtbl, _, allocErr := procGlobalAlloc.Call(gptrAlloc, 4*ptrSize)
	if vtbl == 0 {
		return 0, 0, fmt.Errorf("GlobalAlloc vtbl failed: %w", allocErr)
	}
	writeUintptr(vtbl+0*ptrSize, cbQI)
	writeUintptr(vtbl+1*ptrSize, cbAddRef)
	writeUintptr(vtbl+2*ptrSize, cbRelease)
	writeUintptr(vtbl+3*ptrSize, invokeCB)

	obj, _, allocErr = procGlobalAlloc.Call(gptrAlloc, ptrSize)
	if obj == 0 {
		_, _, _ = procGlobalFree.Call(vtbl)
		return 0, 0, fmt.Errorf("GlobalAlloc obj failed: %w", allocErr)
	}
	writeUintptr(obj, vtbl)
	return obj, vtbl, nil
}

func comSlot(obj uintptr, slot uintptr) uintptr {
	vtbl := readUintptr(obj)
	return readUintptr(vtbl + slot*unsafe.Sizeof(uintptr(0)))
}

func readUintptr(addr uintptr) uintptr {
	var v uintptr
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&v)), addr, unsafe.Sizeof(v))
	return v
}

func writeUintptr(addr uintptr, v uintptr) {
	_, _, _ = procRtlMoveMemory.Call(addr, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v))
}

func createHIconFromICO(ico []byte, size int) uintptr {
	if len(ico) == 0 {
		return 0
	}
	frame, err := ParseICOFrame(ico, size)
	if err != nil || len(frame) == 0 {
		return 0
	}
	hIcon, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&frame[0])),
		uintptr(len(frame)),
		1,          // fIcon = TRUE
		0x00030000, // dwVer
		uintptr(size),
		uintptr(size),
		0, // LR_DEFAULTCOLOR
	)
	return hIcon
}

func hideTitleBarChrome(hwnd uintptr) {
	if procSetWinThemeAttr.Find() != nil {
		return
	}
	mask := uint32(wtncaNoDrawCaption | wtncaNoDrawIcon)
	opts := wtaOptions{
		DwFlags: mask,
		DwMask:  mask,
	}
	_, _, _ = procSetWinThemeAttr.Call(hwnd, wtaNonClient, uintptr(unsafe.Pointer(&opts)), unsafe.Sizeof(opts))
}

func applyLightTitleBar(hwnd uintptr) {
	if procDwmSetWindowAttr.Find() != nil {
		return
	}
	darkOff := uint32(0)
	canvasBg := uint32(0x00F5F5F5) // matches --bg-canvas (#F5F5F5) seamlessly across titlebar, border, and page
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaDarkMode, uintptr(unsafe.Pointer(&darkOff)), unsafe.Sizeof(darkOff))
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&canvasBg)), unsafe.Sizeof(canvasBg))
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaTextColor, uintptr(unsafe.Pointer(&canvasBg)), unsafe.Sizeof(canvasBg))
	_, _, _ = procDwmSetWindowAttr.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&canvasBg)), unsafe.Sizeof(canvasBg))
}
