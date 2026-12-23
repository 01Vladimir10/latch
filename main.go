// Latch is a desktop authenticator that keeps two-factor secrets in a local,
// encrypted vault.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"latch/internal/platform"
)

//go:embed all:frontend/dist
var assets embed.FS

const hiddenArg = platform.HiddenArg

func main() {
	if !testBuild {
		// WebView2 honours --edge-webview-switches on the command line of its
		// host, which would let any program start Latch with a debugger
		// attached. The only argument we accept is our own.
		for _, arg := range os.Args[1:] {
			if arg != hiddenArg {
				log.Fatalf("unsupported argument %q", arg)
			}
		}
		platform.ClearWebViewOverrides()
	}
	if err := platform.Harden(); err != nil {
		log.Printf("hardening: %v", err)
	}

	config, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	dataDir, webData := filepath.Join(config, appName), filepath.Join(cache, appName, "WebView")
	instance := "app.latch.desktop"
	if dir := os.Getenv("LATCH_TEST_DIR"); testBuild && dir != "" {
		dataDir, webData, instance = dir, filepath.Join(dir, "WebView"), instance+".test."+filepath.Base(dir)
	}

	app := newApp(dataDir)
	theme, isDark := windows.SystemDefault, platform.SystemUsesDarkTheme()
	switch app.prefs.Theme {
	case "light":
		theme, isDark = windows.Light, false
	case "dark":
		theme, isDark = windows.Dark, true
	}
	background := options.NewRGB(0xFF, 0xFF, 0xFF) // avoids a flash before the UI loads
	if isDark {
		background = options.NewRGB(0x19, 0x19, 0x19)
	}
	light, dark := windows.RGB(0xF8, 0xF8, 0xF7), windows.RGB(0x20, 0x20, 0x20)

	err = wails.Run(&options.App{
		Title:              appName,
		Width:              1180,
		Height:             760,
		MinWidth:           560,
		MinHeight:          480,
		StartHidden:        slices.Contains(os.Args[1:], hiddenArg),
		BackgroundColour:   background,
		AssetServer:        &assetserver.Options{Assets: assets},
		LogLevelProduction: logger.ERROR,
		OnStartup:          app.startup,
		OnDomReady:         app.domReady,
		OnShutdown:         app.shutdown,
		OnBeforeClose:      app.beforeClose,
		ErrorFormatter:     formatError,
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: instance, OnSecondInstanceLaunch: app.onSecondInstance},
		Bind:               []any{app},
		Windows: &windows.Options{
			WindowClassName:     windowClass,
			ContentProtection:   true,
			WebviewUserDataPath: webData,
			DisablePinchZoom:    true,
			Theme:               theme,
			DLLSearchPaths:      windows.DLLSearchSystem32,
			CustomTheme: &windows.ThemeSettings{
				LightModeTitleBar: light, LightModeTitleBarInactive: light,
				LightModeTitleText: windows.RGB(0x37, 0x35, 0x2F), LightModeTitleTextInactive: windows.RGB(0x9B, 0x9A, 0x97),
				LightModeBorder: windows.RGB(0xE0, 0xE0, 0xDE), LightModeBorderInactive: windows.RGB(0xE9, 0xE9, 0xE7),
				DarkModeTitleBar: dark, DarkModeTitleBarInactive: dark,
				DarkModeTitleText: windows.RGB(0xD4, 0xD4, 0xD4), DarkModeTitleTextInactive: windows.RGB(0x7F, 0x7F, 0x7F),
				DarkModeBorder: windows.RGB(0x37, 0x37, 0x37), DarkModeBorderInactive: windows.RGB(0x2F, 0x2F, 0x2F),
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
