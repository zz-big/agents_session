package main

import (
	"context"
	"io/fs"
	"log"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"asx/frontend"
	"asx/internal/app"
	"asx/internal/app/tailnethost"
	"asx/internal/config"
	"asx/internal/service"
)

func main() {
	cfg, err := config.Default()
	if err != nil {
		log.Fatal(err)
	}
	core, err := app.New(cfg, tailnethost.New)
	if err != nil {
		log.Fatal(err)
	}
	dist, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		log.Fatal(err)
	}

	folders := &Folders{}
	files := &Files{desktop: core.Desktop}
	links := &Links{desktop: core.Desktop}
	wapp := application.New(application.Options{
		Name: "asx",
		Services: []application.Service{
			application.NewService(&lifecycle{core: core}),
			application.NewService(core.Desktop),
			application.NewService(folders),
			application.NewService(files),
			application.NewService(links),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(dist)},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	win := newWindow(wapp, cfg.DataDir)
	folders.window = win
	files.window = win
	newTray(wapp, win, core)

	if err := wapp.Run(); err != nil {
		log.Fatal(err)
	}
}

func newWindow(wapp *application.App, dataDir string) *application.WebviewWindow {
	sizePath := filepath.Join(dataDir, windowFile)
	size, err := readWindowSize(sizePath)
	if err != nil {
		log.Print(err)
	}
	win := wapp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "asx",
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
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		win.Hide()
		e.Cancel()
	})
	wapp.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		win.Show()
	})
	return win
}

func newTray(wapp *application.App, win *application.WebviewWindow, core *app.Core) {
	tray := wapp.SystemTray.New()
	tray.SetTemplateIcon(icons.SystrayMacTemplate)
	menu := wapp.NewMenu()
	menu.Add("Open").OnClick(func(*application.Context) { win.Show() })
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

type Folders struct{ window application.Window }

func (f *Folders) Choose() (string, error) {
	return application.Get().Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(false).
		AttachToWindow(f.window).
		PromptForSingleSelection()
}

type Files struct {
	window  application.Window
	desktop *service.Desktop
}

func (f *Files) RevealAttachment(ctx context.Context, key service.AttachmentKey) error {
	return service.RevealAttachment(ctx, f.desktop, key, func(path string) error {
		return application.Get().Env.OpenFileManager(path, true)
	})
}

func (f *Files) OpenAttachment(ctx context.Context, key service.AttachmentKey) error {
	return service.OpenAttachment(ctx, f.desktop, key, func(path string) error {
		return application.Get().Browser.OpenFile(path)
	})
}

func (f *Files) SaveAttachment(ctx context.Context, machine string, key service.AttachmentKey) (bool, error) {
	return service.SaveAttachment(ctx, f.desktop, machine, key, func(fileName string) (string, error) {
		return application.Get().Dialog.SaveFile().
			SetFilename(fileName).
			CanCreateDirectories(true).
			AttachToWindow(f.window).
			PromptForSingleSelection()
	})
}

type Links struct{ desktop *service.Desktop }

func (l *Links) OpenRemoteLogin(ctx context.Context) error {
	return service.OpenRemoteLogin(ctx, l.desktop, func(url string) error {
		return application.Get().Browser.OpenURL(url)
	})
}
