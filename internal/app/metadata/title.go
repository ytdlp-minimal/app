package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"ytdlp-minimal/internal/app/process"
)

func FetchTitle(ctx context.Context, tools, url string) string {
	// yt-dlp may report warnings even with a valid title. Discard diagnostics
	// separately so the JSON decoder sees stdout only.
	diagnostics, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return ""
	}
	defer diagnostics.Close()
	var output bytes.Buffer
	args := []string{"--ignore-config", "--no-playlist", "--simulate", "--encoding", "utf-8", "--print", "%(title)j", "--", url}
	if err := process.RunWithStderr(ctx, filepath.Join(tools, "yt-dlp.exe"), args, tools, &output, diagnostics); err != nil {
		return ""
	}
	var title string
	if err := json.Unmarshal(output.Bytes(), &title); err != nil {
		return ""
	}
	return strings.TrimSpace(title)
}
