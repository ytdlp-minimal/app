package logs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const MaxCompletedSize int64 = 1 << 20

type logEntry struct {
	name string
	info fs.FileInfo
}

// Rotate only considers regular, directly contained job logs. active is the
// name of an open log, if any. The caller serializes rotation with job starts.
func Rotate(base, active string) error {
	dir := filepath.Join(base, "data", "logs")
	for _, path := range []string{filepath.Join(base, "data"), dir} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("log directory is not a real directory: %s", path)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(-1)
	if err != nil {
		return err
	}
	var files []logEntry
	var total int64
	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if name == active || !(strings.HasPrefix(name, "download-") || strings.HasPrefix(name, "update-")) || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		files = append(files, logEntry{name, info})
		total += info.Size()
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].info.ModTime().Equal(files[j].info.ModTime()) {
			return files[i].name < files[j].name
		}
		return files[i].info.ModTime().Before(files[j].info.ModTime())
	})
	for _, file := range files {
		if total <= MaxCompletedSize {
			break
		}
		info, err := root.Lstat(file.name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !info.Mode().IsRegular() || !os.SameFile(info, file.info) {
			errs = append(errs, fmt.Errorf("log changed during rotation: %s", file.name))
			continue
		}
		if err := root.Remove(file.name); err != nil {
			errs = append(errs, err)
			continue
		}
		total -= file.info.Size()
	}
	return errors.Join(errs...)
}
