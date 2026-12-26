//go:build desktop && embed_frontend && (windows || linux)

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"videocutlist/internal/desktop"
	"videocutlist/internal/web/webassets"
)

func main() {
	root, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	root = filepath.Join(root, "VideoCutList")
	if err = os.MkdirAll(root, 0700); err != nil {
		log.Fatal(err)
	}
	var ctx context.Context
	bridge := desktop.New(root, func(title string) (string, error) {
		return runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{Title: title, CanCreateDirectories: true})
	}, func(name string) (string, error) {
		return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{Title: "Save a new copy", DefaultFilename: name, CanCreateDirectories: true})
	})
	err = wails.Run(&options.App{
		Title: "VideoCutList", Width: 1366, Height: 820, MinWidth: 800, MinHeight: 540,
		BackgroundColour: options.NewRGB(23, 23, 26),
		AssetServer:      &assetserver.Options{Assets: webassets.Embedded()},
		OnStartup:        func(c context.Context) { ctx = c },
		OnShutdown: func(context.Context) {
			if err := bridge.Disconnect(); err != nil {
				log.Print(err)
			}
		},
		Bind:               []any{bridge},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "io.videocutlist.desktop", OnSecondInstanceLaunch: func(options.SecondInstanceData) { runtime.WindowShow(ctx); runtime.WindowUnminimise(ctx) }},
	})
	if err != nil {
		log.Fatal(err)
	}
}
