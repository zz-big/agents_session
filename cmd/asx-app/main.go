package main

import (
	"context"
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"asx/frontend"
	"asx/internal/app"
	"asx/internal/config"
	"asx/internal/service"
)

func main() {
	cfg, err := config.Default()
	if err != nil {
		log.Fatal(err)
	}
	core, err := app.New(cfg)
	if err != nil {
		log.Fatal(err)
	}
	dist, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		log.Fatal(err)
	}

	folders := &Folders{}
	files := &Files{desktop: core.Desktop}
	wapp := application.New(application.Options{
		Name: "asx",
		Services: []application.Service{
			application.NewService(&lifecycle{core: core}),
			application.NewService(core.Desktop),
			application.NewService(folders),
			application.NewService(files),
		},
		Assets: application.AssetOptions{Handler: application.BundledAssetFileServer(dist)},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	win := wapp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "asx",
		Width:  1100,
		Height: 720,
		URL:    "/",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHidden,
			Backdrop: application.MacBackdropTranslucent,
		},
	})
	folders.window = win
	files.window = win
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		win.Hide()
		e.Cancel()
	})
	wapp.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		win.Show()
	})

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

	if err := wapp.Run(); err != nil {
		log.Fatal(err)
	}
}

type lifecycle struct{ core *app.Core }

func (l *lifecycle) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	l.core.Start()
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

func (f *Files) SaveAttachment(ctx context.Context, key service.AttachmentKey) (bool, error) {
	return service.SaveAttachment(ctx, f.desktop, key, func(fileName string) (string, error) {
		return application.Get().Dialog.SaveFile().
			SetFilename(fileName).
			CanCreateDirectories(true).
			AttachToWindow(f.window).
			PromptForSingleSelection()
	})
}
