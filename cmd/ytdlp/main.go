package main

import (
	"log"
	"os"
	"path/filepath"

	"ytdlp-minimal/frontend"
	"ytdlp-minimal/internal/app"
	"ytdlp-minimal/internal/app/logs"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	base := filepath.Dir(exe)
	for _, dir := range []string{"Downloads", "data/config", "data/logs", "data/tools"} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0755); err != nil {
			log.Fatal(err)
		}
	}
	if err := logs.Rotate(base, ""); err != nil {
		log.Printf("log rotation: %v", err)
	}
	service := app.NewService(base)
	desktop := application.New(application.Options{
		Name:        "YTDLP Minimal",
		Description: "Minimal yt-dlp desktop client",
		Services:    []application.Service{application.NewService(service)},
		Assets:      application.AssetOptions{Handler: application.BundledAssetFileServer(frontend.Assets)},
	})
	desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "YTDLP Minimal",
		Width:  800,
		Height: 480,
	})
	if err := desktop.Run(); err != nil {
		log.Fatal(err)
	}
}
