package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"ytdlp-minimal/internal/app/formats"
	applogs "ytdlp-minimal/internal/app/logs"
	"ytdlp-minimal/internal/app/process"

	"golang.org/x/sys/windows"
)

const queueLimit = 10

var processingLine = regexp.MustCompile("(?m)^\\[(Merger|ExtractAudio|VideoRemuxer|Fixup[^\\]]*)\\]")

type DownloadJob struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	TitlePending bool   `json:"titlePending"`
	Quality      string `json:"quality"`
	Format       string `json:"format"`
	State        string `json:"state"`
	Error        string `json:"error"`
}

type QueueStatus struct {
	Active   *DownloadJob   `json:"active"`
	Waiting  []DownloadJob  `json:"waiting"`
	Last     *DownloadJob   `json:"last"`
	Limit    int            `json:"limit"`
	Activity DownloadStatus `json:"activity"`
}

func (s *AppService) GetQueue() QueueStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := QueueStatus{Limit: queueLimit, Waiting: make([]DownloadJob, 0, len(s.queue)), Last: s.last, Activity: s.download}
	status.Activity.Output = strings.ToValidUTF8(status.Activity.Output, "\uFFFD")
	if s.active != nil {
		active := *s.active
		status.Active = &active
	}
	for _, job := range s.queue {
		status.Waiting = append(status.Waiting, *job)
	}
	return status
}

func (s *AppService) StartDownload(rawURL, quality, format string) error {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("enter a valid HTTP or HTTPS video URL")
	}
	if _, err := formats.Options(quality, format); err != nil {
		return err
	}
	tools := s.GetStatus()
	if !tools.YTDLP || !tools.FFmpeg || !tools.FFprobe {
		return errors.New("yt-dlp.exe, ffmpeg.exe and ffprobe.exe are required in data/tools")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || (s.download.Operation == "update" && s.download.State == "running") {
		return errors.New("downloads are unavailable right now")
	}
	if len(s.queue) >= queueLimit {
		return errors.New("download queue is full")
	}
	s.nextID++
	title := s.titleCache[rawURL]
	s.queue = append(s.queue, &DownloadJob{ID: strconv.FormatUint(s.nextID, 10), URL: rawURL, Title: title, TitlePending: title == "", Quality: quality, Format: format, State: "Queued"})
	s.startNext()
	s.refreshTitleWork()
	return nil
}

// startNext requires the service lock.
func (s *AppService) startNext() {
	if s.closing || s.active != nil || len(s.queue) == 0 {
		return
	}
	job := s.queue[0]
	s.queue[0] = nil
	s.queue = s.queue[1:]
	s.active = job
	job.State = "Downloading"
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.download = DownloadStatus{Operation: "download", State: "running"}
	s.workers.Go(func() { s.runDownload(ctx, job) })
}

func (s *AppService) CancelDownload(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil && s.active.ID == id {
		s.active.State = "Cancelling"
		s.active.TitlePending = false
		s.cancel()
		s.refreshTitleWork()
		return nil
	}
	for i, job := range s.queue {
		if job.ID == id {
			job.State = "Cancelled"
			job.TitlePending = false
			s.last = job
			copy(s.queue[i:], s.queue[i+1:])
			s.queue[len(s.queue)-1] = nil
			s.queue = s.queue[:len(s.queue)-1]
			s.refreshTitleWork()
			return nil
		}
	}
	return errors.New("download is no longer in the queue")
}

func (s *AppService) ClearQueue() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearWaiting()
	s.refreshTitleWork()
}

func (s *AppService) clearWaiting() {
	for _, job := range s.queue {
		job.State = "Cancelled"
		job.TitlePending = false
		s.last = job
	}
	s.queue = nil
}

func (s *AppService) ServiceShutdown() error {
	s.mu.Lock()
	s.closing = true
	s.clearWaiting()
	s.refreshTitleWork()
	if s.active != nil {
		s.active.State = "Cancelling"
		s.cancel()
	}
	s.mu.Unlock()
	s.workers.Wait()
	return nil
}

func (s *AppService) runDownload(ctx context.Context, job *DownloadJob) {
	stage, finalPath, logName, err := s.downloadToStage(ctx, job)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		job.State = "Cancelled"
	case err != nil:
		job.State, job.Error = "Failed", err.Error()
	default:
		if err := publishDownload(stage, finalPath, filepath.Join(s.base, "Downloads")); err != nil {
			job.State, job.Error = "Failed", err.Error()
		} else {
			job.State = "Completed"
		}
	}
	if stage != "" {
		if err := os.RemoveAll(stage); err != nil {
			log.Printf("clean download staging directory: %v", err)
		}
	}
	if err := applogs.Rotate(s.base, logName); err != nil {
		log.Printf("log rotation: %v", err)
	}
	s.cancel()
	s.download.State = map[string]string{"Completed": "done", "Cancelled": "cancelled", "Failed": "failed"}[job.State]
	s.download.Error = job.Error
	job.TitlePending = false
	s.last, s.active, s.cancel = job, nil, nil
	s.startNext()
	s.refreshTitleWork()
}

func (s *AppService) downloadToStage(ctx context.Context, job *DownloadJob) (stage, finalPath, openLog string, err error) {
	downloads := filepath.Join(s.base, "Downloads")
	if err = os.MkdirAll(downloads, 0755); err != nil {
		return
	}
	stage, err = os.MkdirTemp(downloads, ".ytdlp-stage-")
	if err != nil {
		return
	}
	logs := filepath.Join(s.base, "data", "logs")
	if err = os.MkdirAll(logs, 0755); err != nil {
		return
	}
	var file *os.File
	file, err = os.CreateTemp(logs, "download-*.log")
	if err != nil {
		return
	}
	s.mu.Lock()
	s.download.LogFile = file.Name()
	s.mu.Unlock()
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			openLog = filepath.Base(file.Name())
			err = errors.Join(err, closeErr)
		}
	}()
	marker := filepath.Join(stage, "result.jsonl")
	tools := filepath.Join(s.base, "data", "tools")
	options, _ := formats.Options(job.Quality, job.Format)
	args := []string{"--ignore-config", "--no-playlist", "--newline", "--windows-filenames", "--no-overwrites",
		"--ffmpeg-location", tools, "--paths", stage, "--print-to-file", "after_move:%(filepath)j", marker, "--no-simulate"}
	args = append(args, options...)
	args = append(args, "--", job.URL)
	err = process.Run(ctx, filepath.Join(tools, "yt-dlp.exe"), args, stage, io.MultiWriter(&downloadWriter{service: s}, file))
	if err != nil {
		return
	}
	var data []byte
	data, err = os.ReadFile(marker)
	if err != nil {
		return
	}
	err = json.Unmarshal(data, &finalPath)
	return
}

func publishDownload(stage, finalPath, downloads string) error {
	name := filepath.Base(finalPath)
	if !strings.EqualFold(filepath.Clean(finalPath), filepath.Join(stage, name)) || strings.EqualFold(name, "result.jsonl") {
		return errors.New("invalid final download path")
	}
	info, err := os.Lstat(finalPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("final download is not a regular file")
	}
	from, err := windows.UTF16PtrFromString(finalPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(filepath.Join(downloads, name))
	if err != nil {
		return err
	}
	if err := windows.MoveFile(from, to); err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return nil
		}
		return fmt.Errorf("move completed download: %w", err)
	}
	return nil
}
