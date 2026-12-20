package main

import (
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"asx/internal/config"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func desktopWindowClass(dataDir string) string {
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
	return fmt.Sprintf("asx-window-%x", key[:16])
}

func reopenDesktop(dataDir string) bool {
	title := windows.StringToUTF16Ptr(config.Name())
	hwnd := w32.FindWindowW(windows.StringToUTF16Ptr(desktopWindowClass(dataDir)), title)
	if hwnd == 0 {
		hwnd = legacyDesktop(dataDir, title)
		if hwnd == 0 {
			return false
		}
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

func legacyDesktop(dataDir string, title *uint16) w32.HWND {
	home, err := os.UserHomeDir()
	if err != nil || !strings.EqualFold(filepath.Clean(dataDir), filepath.Join(home, "."+config.Name())) {
		return 0
	}
	hwnd := w32.FindWindowW(windows.StringToUTF16Ptr("WailsWebviewWindow"), title)
	if hwnd == 0 {
		return 0
	}
	_, pid := w32.GetWindowThreadProcessId(hwnd)
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(process)
	name := make([]uint16, 32768)
	length := uint32(len(name))
	if err := windows.QueryFullProcessImageName(process, 0, &name[0], &length); err != nil {
		return 0
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(strings.TrimSuffix(windows.UTF16ToString(name[:length]), "~"), exe) {
		return 0
	}
	return hwnd
}

func startupError(err error) {
	log.Print(err)
	if _, dialogErr := windows.MessageBox(0, windows.StringToUTF16Ptr(err.Error()), windows.StringToUTF16Ptr(config.Name()), windows.MB_OK|windows.MB_ICONERROR); dialogErr != nil {
		log.Print(dialogErr)
	}
	os.Exit(1)
}
