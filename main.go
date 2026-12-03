package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"os"

	"airoute/internal/hosts"
	"airoute/internal/singleinstance"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/windows/icon.ico
var trayIconICO []byte

//go:embed build/appicon.png
var trayIconPNG []byte

func main() {
	var applyHostsPath string
	var cleanHosts bool
	var minimized bool

	flag.StringVar(&applyHostsPath, "apply-hosts", "", "Apply temporary file directly to system hosts and exit")
	flag.BoolVar(&cleanHosts, "clean-hosts", false, "Clean AIRoute rules from system hosts and exit")
	flag.BoolVar(&minimized, "minimized", false, "Start minimized to system tray")
	flag.Parse()

	// Elevated or CLI helper mode: apply hosts directly
	if applyHostsPath != "" {
		data, err := os.ReadFile(applyHostsPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to read temp hosts file %s: %v\n", applyHostsPath, err)
			os.Exit(1)
		}
		mgr := hosts.NewManager()
		if err := os.WriteFile(mgr.GetHostsPath(), data, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "failed to write system hosts: %v\n", err)
			os.Exit(1)
		}
		_ = hosts.FlushDNS()
		os.Exit(0)
	}

	// Elevated or CLI helper mode: clean hosts directly
	if cleanHosts {
		mgr := hosts.NewManager()
		if err := mgr.ClearRoute(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to clean hosts: %v\n", err)
			os.Exit(1)
		}
		_ = hosts.FlushDNS()
		os.Exit(0)
	}

	// Normal Wails GUI startup
	app := NewApp()

	instanceLock, acquired, err := singleinstance.Acquire("airoute", app.ShowWindow)
	if !acquired {
		if err == nil {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "singleinstance warning: %v\n", err)
		if errors.Is(err, singleinstance.ErrAlreadyRunning) {
			os.Exit(0)
		}
	}
	if instanceLock != nil {
		defer func() {
			_ = instanceLock.Close()
		}()
	}

	trayOK := app.initTray(trayIconICO, trayIconPNG)

	startState := options.Normal
	startHidden := false
	if minimized {
		if trayOK {
			startHidden = true
		} else {
			startState = options.Minimised
		}
	}

	err = wails.Run(&options.App{
		Title:            "AIRoute",
		Width:            880,
		Height:           760,
		MinWidth:         740,
		MinHeight:        620,
		StartHidden:      startHidden,
		WindowStartState: startState,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 13, G: 17, B: 23, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
