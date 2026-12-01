package main

import (
	"log"
	"path/filepath"
	"runtime"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

var (
	view      webview2.WebView
	hwnd      uintptr
	oldProc   uintptr
	isFull    bool
	oldStyle  uintptr
	placement struct {
		Length, Flags, ShowCmd uint32
		Min, Max               [2]int32
		Normal                 [4]int32
	}
)

func call(name string, args ...uintptr) uintptr {
	r, _, _ := user32.NewProc(name).Call(args...)
	return r
}

func hasWebView() bool {
	v, err := webviewloader.GetInstalledVersion()
	if err != nil {
		log.Println("WebView2:", err)
	}
	return err == nil && v != ""
}

func windowProc(h, msg, wp, lp uintptr) uintptr {
	if msg == 0x0010 && rec.On() { // WM_CLOSE
		t, _ := windows.UTF16PtrFromString("TapoWin")
		m, _ := windows.UTF16PtrFromString("Há uma gravação em andamento. Fechar encerra a gravação. Deseja fechar?")
		if call("MessageBoxW", h, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x4|0x30|0x100) != 6 { // IDYES
			return 0
		}
	}
	return call("CallWindowProcW", oldProc, h, msg, wp, lp)
}

// runWindow abre a janela própria e só retorna quando ela é fechada.
func runWindow(url, dataDir string) bool {
	scale := func(v uint) uint {
		if dpi := call("GetDpiForSystem"); dpi > 0 {
			return v * uint(dpi) / 96
		}
		return v
	}
	width := min(scale(1280), uint(call("GetSystemMetrics", 0)))
	height := min(scale(800), uint(call("GetSystemMetrics", 1)))
	view = webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(dataDir, "webview"),
		WindowOptions: webview2.WindowOptions{Title: "TapoWin", Width: width, Height: height, IconId: 2, Center: true},
	})
	if view == nil {
		return false
	}
	hwnd = uintptr(view.Window())
	index := int32(-4) // GWLP_WNDPROC
	oldProc = call("SetWindowLongPtrW", hwnd, uintptr(index), windows.NewCallback(windowProc))
	darkTitleBar(hwnd)
	view.SetSize(int(min(scale(640), width)), int(min(scale(540), height)), webview2.HintMin)
	view.Navigate(url)
	view.Run()
	return true
}

// darkTitleBar pinta a barra de título com a cor da interface (a cor exata exige Windows 11).
func darkTitleBar(h uintptr) {
	set := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	for _, a := range []struct{ id, value uint32 }{
		{20, 1},          // modo escuro
		{35, 0x0022140F}, // fundo #0F1422 (formato BGR)
		{36, 0x00F7F0ED}, // texto #EDF0F7
	} {
		v := a.value
		set.Call(h, uintptr(a.id), uintptr(unsafe.Pointer(&v)), 4)
	}
	// SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_FRAMECHANGED
	call("SetWindowPos", h, 0, 0, 0, 0, 0, 0x0027)
}

// showExisting traz para a frente a janela de uma cópia que já está aberta.
func showExisting(url, dataDir string) {
	class, _ := windows.UTF16PtrFromString("webview")
	title, _ := windows.UTF16PtrFromString("TapoWin")
	if h := call("FindWindowW", uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title))); h != 0 {
		if call("IsIconic", h) != 0 {
			call("ShowWindow", h, 9) // SW_RESTORE
		}
		call("SetForegroundWindow", h)
		return
	}
	openWindow(url, dataDir)
}

func setFullscreen(on bool) {
	view.Dispatch(func() {
		if on == isFull {
			return
		}
		index := int32(-16) // GWL_STYLE
		if on {
			var info struct {
				Size          uint32
				Monitor, Work [4]int32
				Flags         uint32
			}
			info.Size = uint32(unsafe.Sizeof(info))
			placement.Length = uint32(unsafe.Sizeof(placement))
			monitor := call("MonitorFromWindow", hwnd, 2)
			if call("GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) == 0 {
				return
			}
			call("GetWindowPlacement", hwnd, uintptr(unsafe.Pointer(&placement)))
			oldStyle = call("GetWindowLongPtrW", hwnd, uintptr(index))
			call("SetWindowLongPtrW", hwnd, uintptr(index), oldStyle&^uintptr(0x00CF0000))
			m := info.Monitor
			call("SetWindowPos", hwnd, 0, uintptr(m[0]), uintptr(m[1]), uintptr(m[2]-m[0]), uintptr(m[3]-m[1]), 0x0220)
		} else {
			call("SetWindowLongPtrW", hwnd, uintptr(index), oldStyle)
			call("SetWindowPlacement", hwnd, uintptr(unsafe.Pointer(&placement)))
			call("SetWindowPos", hwnd, 0, 0, 0, 0, 0, 0x0227)
		}
		isFull = on
	})
}

// keepAwake impede o PC de suspender durante a gravação (a tela pode desligar).
func keepAwake() func() {
	stop := make(chan struct{})
	go func() {
		runtime.LockOSThread() // o estado vale por thread
		defer runtime.UnlockOSThread()
		set := kernel32.NewProc("SetThreadExecutionState")
		set.Call(0x80000001) // ES_CONTINUOUS | ES_SYSTEM_REQUIRED
		<-stop
		set.Call(0x80000000)
	}()
	return func() { close(stop) }
}
