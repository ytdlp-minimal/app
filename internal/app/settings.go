package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"ytdlp-minimal/internal/app/formats"
)

type Settings struct {
	Theme   string `json:"theme"`
	Quality string `json:"quality"`
	Format  string `json:"format"`
}

func (s *AppService) GetSettings() Settings {
	v := Settings{Theme: "system", Quality: "best", Format: "auto"}
	b, err := os.ReadFile(filepath.Join(s.base, "data", "config", "settings.json"))
	if err == nil {
		_ = json.Unmarshal(b, &v)
	}
	return v
}
func (s *AppService) SaveSettings(v Settings) error {
	if v.Theme != "system" && v.Theme != "light" && v.Theme != "dark" {
		v.Theme = "system"
	}
	q := v.Quality
	if v.Format == "mp3" {
		q = "best"
	}
	if _, err := formats.Options(q, v.Format); err != nil {
		return err
	}
	dir := filepath.Join(s.base, "data", "config")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "settings.json"), b, 0600)
}
func (s *AppService) OpenDownloads() error {
	return exec.Command("explorer.exe", filepath.Join(s.base, "Downloads")).Start()
}
