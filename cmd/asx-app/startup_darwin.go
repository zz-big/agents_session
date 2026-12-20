package main

import (
	_ "embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"asx/internal/config"
)

//go:embed tray.png
var trayIcon []byte

func desktopWindowClass(string) string { return "" }
func reopenDesktop(string) bool        { return false }
func startupError(err error)           { log.Fatal(err) }

func followReopen(wapp *application.App, win *application.WebviewWindow) (hidden func()) {
	wapp.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { win.Show() })
	return func() {}
}

func showWindow(win *application.WebviewWindow) { win.Show() }

func decorateTray(tray *application.SystemTray, _ func()) {
	tray.SetTemplateIcon(trayIcon)
	if channel := config.Channel(); channel != "" {
		tray.SetLabel(channel)
	}
}
