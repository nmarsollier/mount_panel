package main

import (
	"context"
	"embed"
	"log"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/nmarsollier/mount_panel/internal/alpaca"
	"github.com/nmarsollier/mount_panel/internal/alpacafocuser"
	"github.com/nmarsollier/mount_panel/internal/alpacaswitch"
	"github.com/nmarsollier/mount_panel/internal/alpacatelescope"
	"github.com/nmarsollier/mount_panel/internal/alpacaweather"
	"github.com/nmarsollier/mount_panel/internal/amb"
	"github.com/nmarsollier/mount_panel/internal/database"
	"github.com/nmarsollier/mount_panel/internal/eaf"
	"github.com/nmarsollier/mount_panel/internal/fan"
	"github.com/nmarsollier/mount_panel/internal/mount"
	"github.com/nmarsollier/mount_panel/internal/ui"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Disable GIN's debug route logging before composing the router.
	gin.SetMode(gin.ReleaseMode)

	// Start the event log: an embedded SQLite database that records every Alpaca
	// command/response, mount command and sensor reading asynchronously.
	if err := database.Init(database.DefaultDBPath()); err != nil {
		log.Printf("WARN Main: event log unavailable: %v", err)
	}
	defer database.Close()

	// Start the mount model: a single connection attempt at startup; the user
	// re-connects manually from the UI when it is unplugged.
	mount.Init()

	// Start the accessory models (focuser, fan, ambient/vibration) each on
	// their own serial link.
	eaf.Init()
	fan.Init()
	amb.Init()

	// Serve Alpaca (N.I.N.A./PHD2) in the background alongside the GUI. The
	// router is composed here — the single point that knows all four logical
	// adapters — and the common infrastructure owns serving and discovery.
	go func() {
		if err := alpaca.Serve(composeRouter()); err != nil {
			log.Printf("ERROR Alpaca: %v", err)
		}
	}()

	app := ui.NewApp()

	runErr := wails.Run(&options.App{
		Title:  "Mount Panel",
		Width:  700,
		Height: 600,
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

	// Gracefully shut down the Alpaca HTTP server and discovery listener.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := alpaca.Shutdown(shutdownCtx); err != nil {
		log.Printf("WARN Alpaca: shutdown: %v", err)
	}

	if runErr != nil {
		log.Printf("ERROR Main: %v", runErr)
		os.Exit(1)
	}
}

// composeRouter builds the Alpaca engine, registers the common management
// endpoints and the four logical adapters, and records the complete device
// inventory. It is the single composition point: the common infrastructure and
// each adapter know nothing about how the others are composed. It builds a fresh
// engine so tests can compose an isolated router repeatedly.
func composeRouter() *gin.Engine {
	engine := alpaca.NewRouter()
	alpaca.InitManagement(engine)
	alpaca.SetConfiguredDevices(configuredDevices())
	alpacatelescope.Init(engine)
	alpacafocuser.Init(engine)
	alpacaswitch.Init(engine)
	alpacaweather.Init(engine)
	return engine
}

// configuredDevices assembles the complete logical device inventory at the
// composition point, preserving the established ordering (Telescope, Focuser,
// ObservingConditions, Switch).
func configuredDevices() []alpaca.DeviceInfo {
	devices := append([]alpaca.DeviceInfo{}, alpacatelescope.Devices()...)
	devices = append(devices, alpacafocuser.Devices()...)
	devices = append(devices, alpacaweather.Devices()...)
	return append(devices, alpacaswitch.Devices()...)
}
