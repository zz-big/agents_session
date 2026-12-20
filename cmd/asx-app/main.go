package main

import (
	"context"
	_ "embed"
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"asx/frontend"
	"asx/internal/app"
	"asx/internal/app/tailnethost"
	"asx/internal/config"
	"asx/internal/service"
)

//go:embed tray.png
var trayIcon []byte

//go:embed app-icon.png
var appIcon []byte

func main() {
	cfg, err := config.Default()
	if err != nil {
		startupError(err)
		return
	}
	shell := &windowShell{}
	core, err := app.New(cfg, tailnethost.New, shell)
	if err != nil {
		if errors.Is(err, app.ErrInUse) && reopenDesktop(cfg.DataDir) {
			return
		}
		startupError(err)
		return
	}
	dist, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		startupError(errors.Join(err, core.Stop()))
		return
	}

	wapp := application.New(application.Options{
		Name: config.Name(),
		Services: []application.Service{
			application.NewService(&lifecycle{core: core}),
			application.NewService(core.Desktop),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(dist)},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			WndClass:                      desktopWindowClass(cfg.DataDir),
			DisableQuitOnLastWindowClosed: true,
			WebviewUserDataPath:           filepath.Join(cfg.DataDir, "webview"),
		},
	})

	win := newWindow(wapp, cfg.DataDir)
	shell.window = win
	newTray(wapp, win, core)

	if err := wapp.Run(); err != nil {
		startupError(errors.Join(err, core.Stop()))
	}
}

func newWindow(wapp *application.App, dataDir string) *application.WebviewWindow {
	sizePath := app.WindowFile(dataDir)
	size, err := readWindowSize(sizePath)
	if err != nil {
		log.Print(err)
	}
	win := wapp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     config.Name(),
		Width:     size.Width,
		Height:    size.Height,
		MinWidth:  minWindowSize.Width,
		MinHeight: minWindowSize.Height,
		URL:       "/",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHidden,
			Backdrop: application.MacBackdropTranslucent,
		},
	})
	sizes := &windowSizeSaver{path: sizePath, schedule: afterQuiet(500 * time.Millisecond), save: writeWindowSize, fail: func(err error) { log.Print(err) }}
	win.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
		if win.IsMaximised() || win.IsFullscreen() {
			sizes.discard()
			return
		}
		w, h := win.Size()
		sizes.resized(windowSize{Width: w, Height: h})
	})
	var hidden atomic.Bool
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		hidden.Store(true)
		win.Hide()
		e.Cancel()
	})
	switch runtime.GOOS {
	case "darwin":
		wapp.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { win.Show() })
	case "windows":
		win.OnWindowEvent(events.Windows.WindowShow, func(*application.WindowEvent) {
			if win.IsVisible() && hidden.Swap(false) {
				win.Show()
			}
		})
	}
	return win
}

func newTray(wapp *application.App, win *application.WebviewWindow, core *app.Core) {
	tray := wapp.SystemTray.New()
	open := func() {
		win.Show()
		if runtime.GOOS == "windows" {
			if win.IsMinimised() {
				win.UnMinimise()
			}
			win.Focus()
		}
	}
	if runtime.GOOS == "windows" {
		tray.SetIcon(appIcon)
		tray.SetTooltip(config.Name())
		tray.OnClick(open)
	} else {
		tray.SetTemplateIcon(trayIcon)
		if channel := config.Channel(); channel != "" {
			tray.SetLabel(channel)
		}
	}
	menu := wapp.NewMenu()
	menu.Add("Open").OnClick(func(*application.Context) { open() })
	menu.AddSeparator()
	menu.Add("Pause capture").OnClick(func(*application.Context) { core.Control.Pause() })
	menu.Add("Resume capture").OnClick(func(*application.Context) { core.Control.Resume() })
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) { wapp.Quit() })
	tray.SetMenu(menu)
}

type lifecycle struct{ core *app.Core }

func (l *lifecycle) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	l.core.Start()
	if err := service.EnsureCommand(ctx, l.core.Desktop); err != nil {
		log.Print(err)
	}
	return nil
}

func (l *lifecycle) ServiceShutdown() error { return l.core.Stop() }

type windowShell struct{ window application.Window }

func (s *windowShell) ChooseFolder() (string, error) {
	return application.Get().Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(false).
		AttachToWindow(s.window).
		PromptForSingleSelection()
}

func (s *windowShell) ChooseSaveFile(name string) (string, error) {
	return application.Get().Dialog.SaveFile().
		SetFilename(name).
		CanCreateDirectories(true).
		AttachToWindow(s.window).
		PromptForSingleSelection()
}

func (s *windowShell) Reveal(path string) error {
	return application.Get().Env.OpenFileManager(path, true)
}

func (s *windowShell) Open(path string) error { return application.Get().Browser.OpenFile(path) }

func (s *windowShell) MoveToTrash(path string) error { return moveToTrash(path) }

func (s *windowShell) Quit() { application.Get().Quit() }

func (s *windowShell) OpenURL(url string) error { return application.Get().Browser.OpenURL(url) }
