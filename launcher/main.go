package main

import (
	"context"
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	wails_runtime "github.com/wailsapp/wails/v2/pkg/runtime"

	"launcher/pkg/config"
	"launcher/pkg/profile"
)

//go:embed all:frontend/dist
var assets embed.FS

const biliLoginQA = profile.BiliLoginQA

func main() {
	// The dedicated login child runs before Wails, with no launcher bindings
	// or room/config access. It reports only through inherited anonymous pipes.
	if len(os.Args) == 2 && os.Args[1] == biliLoginWindowFlag {
		if err := runBiliLoginChild(); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := dispatch(os.Args[1:], os.Getenv); err != nil {
		println("Error:", err.Error())
	}
}

// Dispatch seams. Tests replace them to verify that the player-window mode
// never constructs the launcher App (which would read private configuration
// and could start services).
var (
	runLauncherWindowFunc = runLauncherWindow
	runPlayerWindowFunc   = runPlayerWindow
)

// dispatch chooses the process role before NewApp is called. The player window
// is a separate, capability-free process and therefore never touches the
// single-instance lock or the service manager.
func dispatch(args []string, getenv func(string) string) error {
	mode, spec, err := parseLaunchMode(args, getenv)
	if err != nil {
		return err
	}
	if mode == launchModePlayerWindow {
		return runPlayerWindowFunc(spec)
	}
	return runLauncherWindowFunc()
}

func runLauncherWindow() error {
	// Wails builds bindings by running main, and takes the Windows single-
	// instance lock only inside Run. Neither the generator nor a second
	// launcher should even search for credentials. Hold early UI calls until
	// the primary window's OnStartup has finished loading the profile.
	app := newLauncherShell()
	app.mu.Lock()
	started := make(chan struct{})

	// Create application with options
	opts := &options.App{
		Windows:   &winoptions.Options{Messages: crashMessages("启动器", rtssRunning())},
		Title:     "ListenTogether · 一起听",
		Width:     1280,
		MinWidth:  960,
		MinHeight: 600,
		Height:    720,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 248, G: 250, B: 252, A: 1},
		OnStartup: func(ctx context.Context) {
			defer app.mu.Unlock()
			app.loadVaultConfig()
			app.startup(ctx)
			close(started)
		},
		OnDomReady:    watchWebViewMemory,
		OnBeforeClose: app.beforeClose,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "cc0d6049-79e3-46c4-9db9-d36691411c02",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				select {
				case <-started:
					wails_runtime.WindowUnminimise(app.ctx)
					wails_runtime.WindowShow(app.ctx)
				default:
				}
			},
		},
		Bind: []interface{}{
			app,
		},
	}
	if biliLoginQA {
		opts.Title += " · 本机验收"
		opts.SingleInstanceLock.UniqueId = "a129317f-9921-4740-8f5d-b7a7f4ab0578"
		opts.Windows.WebviewUserDataPath = filepath.Join(config.GetBaseDir(), "qa-launcher-profile")
	}
	err := wails.Run(opts)
	if err != nil {
		return fmt.Errorf("启动器窗口启动失败：%w", err)
	}
	return nil
}

// Wails displays this only when its WebView2 browser process exits unexpectedly.
func crashMessages(window string, rtss bool) *winoptions.Messages {
	m := winoptions.DefaultMessages()
	m.WebView2ProcessCrash = "WebView2 意外退出，请重新打开" + window + "。"
	if rtss {
		m.WebView2ProcessCrash += "\n\n启动时检测到 RTSS，可能存在兼容问题。若反复黑屏，可在 RTSS 中添加 msedgewebview2.exe，将该项的 Application detection level 设为 None 后重开一起听。保留 Global 和游戏设置。此项也会影响其他 WebView2 应用。"
	}
	return m
}
