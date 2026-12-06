package main

import (
	"context"
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/events"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/mountaplaca"
	"github.com/nmarsollier/mount_panel/internal/ui"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Start the event log: an embedded SQLite database that records every Alpaca
	// command/response, mount command and sensor reading asynchronously.
	if err := events.Init(events.DefaultDBPath()); err != nil {
		log.Printf("WARN Main: event log unavailable: %v", err)
	}
	defer events.Close()

	// Start the mount model: a single connection attempt at startup; the user
	// re-connects manually from the UI when it is unplugged.
	mount.Init()

	// Start the accessory models (focuser, fan, ambient/vibration) each on
	// their own serial link.
	eaf.Init()
	fan.Init()
	amb.Init()

	// Serve Alpaca (N.I.N.A./PHD2) in the background alongside the GUI.
	go mountaplaca.Start()

	app := ui.NewApp()

	err := wails.Run(&options.App{
		Title:  "Mount Panel",
		Width:  600,
		Height: 500,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnBeforeClose: func(ctx context.Context) bool {
			choice, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type:          runtime.QuestionDialog,
				Title:         "Quit Mount Panel",
				Message:       "Are you sure you want to quit?",
				Buttons:       []string{"Quit", "Cancel"},
				DefaultButton: "Cancel",
				CancelButton:  "Cancel",
			})
			if err != nil {
				return true // on error, keep the app open
			}
			// On Windows the dialog ignores Buttons and shows a Yes/No box,
			// so the confirm answer comes back as "Yes" instead of "Quit".
			return choice != "Quit" && choice != "Yes"
		},
		Bind: []any{app},
	})
	if err != nil {
		log.Printf("ERROR Main: %v", err)
		os.Exit(1)
	}
}
