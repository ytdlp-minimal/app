package tests

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"ytdlp-minimal/internal/app/logs"
)

func TestRotateLogs(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data", "logs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	makeFile := func(name string, size int, age time.Duration) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
		tm := time.Now().Add(age)
		if err := os.Chtimes(p, tm, tm); err != nil {
			t.Fatal(err)
		}
	}
	makeFile("download-old.log", 600000, -3*time.Hour)
	makeFile("update-new.log", 600000, -time.Hour)
	makeFile("download-active.log", 900000, -4*time.Hour)
	makeFile("other.log", 900000, -5*time.Hour)
	if err := os.Mkdir(filepath.Join(dir, "download-directory.log"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := logs.Rotate(base, "download-active.log"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "download-old.log")); !os.IsNotExist(err) {
		t.Fatalf("old log remains: %v", err)
	}
	for _, name := range []string{"update-new.log", "download-active.log", "other.log", "download-directory.log"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s removed: %v", name, err)
		}
	}
}
func TestRotateLogsExactLimitAndOversized(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data", "logs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "download-one.log")
	if err := os.WriteFile(p, make([]byte, logs.MaxCompletedSize), 0600); err != nil {
		t.Fatal(err)
	}
	if err := logs.Rotate(base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, logs.MaxCompletedSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := logs.Rotate(base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("oversized log remains: %v", err)
	}
}
func TestRotateLogsIgnoresSymlink(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "data", "logs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "target")
	if err := os.WriteFile(target, make([]byte, logs.MaxCompletedSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "download-link.log")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := logs.Rotate(base, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}
func TestRotateLogsRejectsLinkedDirectory(t *testing.T) {
	base := t.TempDir()
	data := filepath.Join(base, "data")
	if err := os.Mkdir(data, 0755); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	p := filepath.Join(target, "download-outside.log")
	if err := os.WriteFile(p, make([]byte, logs.MaxCompletedSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(data, "logs")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := logs.Rotate(base, ""); err == nil {
		t.Fatal("accepted linked log directory")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}
