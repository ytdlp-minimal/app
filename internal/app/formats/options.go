package formats

import "fmt"

// Options only accepts choices offered by the application. Video
// formats use compatible source streams and remuxing, not video transcoding.
func Options(quality, format string) ([]string, error) {
	limit := ""
	switch quality {
	case "best":
	case "2160", "1440", "1080", "720", "480", "360":
		limit = "[height<=" + quality + "]"
	default:
		return nil, fmt.Errorf("unsupported quality: %q", quality)
	}

	var args []string
	var template string
	switch format {
	case "auto":
		args = []string{"--format", "bv*" + limit + "+ba/b" + limit}
	case "mp4":
		args = []string{"--format", "bv*[ext=mp4]" + limit + "+ba[ext=m4a]/b[ext=mp4]" + limit, "--merge-output-format", "mp4"}
	case "mkv":
		args = []string{"--format", "bv*" + limit + "+ba/b" + limit, "--merge-output-format", "mkv", "--remux-video", "mkv"}
	case "webm":
		args = []string{"--format", "bv*[ext=webm]" + limit + "+ba[ext=webm]/b[ext=webm]" + limit, "--merge-output-format", "webm"}
	case "mp3":
		if quality != "best" {
			return nil, fmt.Errorf("video resolution does not apply to MP3")
		}
		args = []string{"--format", "ba/b", "--extract-audio", "--audio-format", "mp3", "--audio-quality", "0"}
		template = "%(title).120B [%(id)s] [audio].%(ext)s"
	default:
		return nil, fmt.Errorf("unsupported format: %q", format)
	}
	if template == "" {
		// Record the actual source height, not merely the requested maximum.
		// The format tag also avoids collisions with another container choice.
		template = "%(title).120B [%(id)s] [" + format + "] [%(height)sp].%(ext)s"
	}
	return append(args, "--output", template), nil
}
