package tests

import (
	"slices"
	"strings"
	"testing"
	"ytdlp-minimal/internal/app/formats"
)

func TestDownloadOptions(t *testing.T) {
	cases := []struct{ quality, format, selector, flag, value string }{
		{"best", "auto", "bv*+ba/b", "", ""},
		{"1080", "mp4", "bv*[ext=mp4][height<=1080]+ba[ext=m4a]/b[ext=mp4][height<=1080]", "--merge-output-format", "mp4"},
		{"720", "mkv", "bv*[height<=720]+ba/b[height<=720]", "--remux-video", "mkv"},
		{"2160", "webm", "bv*[ext=webm][height<=2160]+ba[ext=webm]/b[ext=webm][height<=2160]", "--merge-output-format", "webm"},
		{"best", "mp3", "ba/b", "--audio-format", "mp3"},
	}
	for _, tc := range cases {
		t.Run(tc.quality+"/"+tc.format, func(t *testing.T) {
			args, err := formats.Options(tc.quality, tc.format)
			if err != nil {
				t.Fatal(err)
			}
			if !hasPair(args, "--format", tc.selector) {
				t.Fatalf("wrong selector: %v", args)
			}
			if tc.flag != "" && !hasPair(args, tc.flag, tc.value) {
				t.Fatalf("missing %s %s: %v", tc.flag, tc.value, args)
			}
			if slices.Contains(args, "--recode-video") {
				t.Fatal("unexpected video transcoding")
			}
			i := slices.Index(args, "--output")
			if i < 0 || i+1 >= len(args) {
				t.Fatal("missing output template")
			}
			if tc.format == "mp3" {
				if !slices.Contains(args, "--extract-audio") || !hasPair(args, "--audio-quality", "0") || strings.Contains(args[i+1], "%(height)s") {
					t.Fatalf("invalid MP3 options: %v", args)
				}
			} else if !strings.Contains(args[i+1], "%(height)sp") {
				t.Fatal("actual video height is not in filename")
			}
		})
	}
}

func TestEveryVideoQuality(t *testing.T) {
	for _, q := range []string{"2160", "1440", "1080", "720", "480", "360"} {
		for _, f := range []string{"auto", "mp4", "mkv", "webm"} {
			args, err := formats.Options(q, f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(args[1], "[height<="+q+"]") != 2 {
				t.Fatalf("missing cap on separate or combined fallback: %v", args)
			}
		}
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, tc := range [][2]string{{"9999", "mp4"}, {"720][ext=webm", "mp4"}, {"best", "--exec"}, {"1080", "mp3"}, {"", "auto"}} {
		if _, err := formats.Options(tc[0], tc[1]); err == nil {
			t.Fatalf("accepted invalid options: %v", tc)
		}
	}
}

func hasPair(args []string, flag, value string) bool {
	i := slices.Index(args, flag)
	return i >= 0 && i+1 < len(args) && args[i+1] == value
}
