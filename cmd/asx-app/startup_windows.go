package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unsafe"

	"asx/internal/config"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

//go:embed app-icon.png
var appIcon []byte

func desktopWindowClass(dataDir string) string {
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
	return fmt.Sprintf("asx-window-%x", key[:16])
}

func reopenDesktop(dataDir string) bool {
	title := windows.StringToUTF16Ptr(config.Name())
	hwnd := w32.FindWindowW(windows.StringToUTF16Ptr(desktopWindowClass(dataDir)), title)
	if hwnd == 0 {
		return false
	}
	placement := w32.WINDOWPLACEMENT{}
	placement.Length = uint32(unsafe.Sizeof(placement))
	if !w32.GetWindowPlacement(hwnd, &placement) {
		return false
	}
	show := w32.SW_SHOW
	if placement.ShowCmd == w32.SW_SHOWMINIMIZED {
		show = w32.SW_RESTORE
	}
	if !w32.ShowWindowAsync(hwnd, show) {
		return false
	}
	if w32.SetForegroundWindow(hwnd) == 0 {
		w32.FlashWindow(hwnd, true)
	}
	return true
}

func startupError(err error) {
	log.Print(err)
	if _, dialogErr := windows.MessageBox(0, windows.StringToUTF16Ptr(err.Error()), windows.StringToUTF16Ptr(config.Name()), windows.MB_OK|windows.MB_ICONERROR); dialogErr != nil {
		log.Print(dialogErr)
	}
	os.Exit(1)
}

func followReopen(_ *application.App, win *application.WebviewWindow) (hidden func()) {
	var closed atomic.Bool
	win.OnWindowEvent(events.Windows.WindowShow, func(*application.WindowEvent) {
		if win.IsVisible() && closed.Swap(false) {
			win.Show()
		}
	})
	return func() { closed.Store(true) }
}

func showWindow(win *application.WebviewWindow) {
	win.Show()
	if win.IsMinimised() {
		win.UnMinimise()
	}
	win.Focus()
}

func decorateTray(tray *application.SystemTray, open func()) {
	tray.SetIcon(appIcon)
	tray.SetTooltip(config.Name())
	tray.OnClick(open)
}
