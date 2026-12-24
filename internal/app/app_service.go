package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	applogs "ytdlp-minimal/internal/app/logs"

	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

type AppService struct {
	base        string
	mu          sync.Mutex
	download    DownloadStatus
	queue       []*DownloadJob
	active      *DownloadJob
	last        *DownloadJob
	nextID      uint64
	cancel      context.CancelFunc
	closing     bool
	workers     sync.WaitGroup
	titleCache  map[string]string
	titleURL    string
	cancelTitle context.CancelFunc
}

type Status struct {
	Version string `json:"version"`
	YTDLP   bool   `json:"ytdlp"`
	FFmpeg  bool   `json:"ffmpeg"`
	FFprobe bool   `json:"ffprobe"`
}

type DownloadStatus struct {
	Operation string `json:"operation"`
	State     string `json:"state"`
	Output    string `json:"output"`
	Error     string `json:"error"`
	LogFile   string `json:"logFile"`
}

func (s *AppService) GetStatus() Status {
	exists := func(name string) bool {
		f, err := os.Stat(filepath.Join(s.base, "data", "tools", name))
		return err == nil && f.Mode().IsRegular()
	}
	return Status{Version: "0.1.0", YTDLP: exists("yt-dlp.exe"), FFmpeg: exists("ffmpeg.exe"), FFprobe: exists("ffprobe.exe")}
}

func (s *AppService) GetDownloadStatus() DownloadStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.download
	if result.State == "" {
		result.State = "idle"
	}
	result.Output = strings.ToValidUTF8(result.Output, "\uFFFD")
	return result
}

// GetYTDLPVersion reads the actual executable version, not the app version.
func (s *AppService) GetYTDLPVersion() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.active != nil || len(s.queue) != 0 || s.download.State == "running" {
		return "", errors.New("yt-dlp is busy")
	}
	return s.readYTDLPVersion()
}

func (s *AppService) readYTDLPVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tools := filepath.Join(s.base, "data", "tools")
	cmd := exec.CommandContext(ctx, filepath.Join(tools, "yt-dlp.exe"), "--ignore-config", "--version")
	cmd.Dir = tools
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read yt-dlp version: %w", err)
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return "", errors.New("yt-dlp returned an empty version")
	}
	return version, nil
}

// StartUpdate invokes the executable's own updater on its current release channel.
func (s *AppService) StartUpdate() error {
	if !s.GetStatus().YTDLP {
		return errors.New("yt-dlp.exe was not found in data/tools")
	}
	tools := filepath.Join(s.base, "data", "tools")
	cmd := exec.Command(filepath.Join(tools, "yt-dlp.exe"), "--ignore-config", "--update")
	cmd.Dir = tools
	return s.startJob("update", cmd)
}

func (s *AppService) startJob(operation string, cmd *exec.Cmd) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.active != nil || len(s.queue) != 0 || s.cancelTitle != nil || s.download.State == "running" {
		return errors.New("another yt-dlp operation is already running")
	}
	logs := filepath.Join(s.base, "data", "logs")
	if err := os.MkdirAll(logs, 0755); err != nil {
		return err
	}
	logFile, err := os.CreateTemp(logs, operation+"-*.log")
	if err != nil {
		return err
	}
	s.download = DownloadStatus{Operation: operation, State: "running", LogFile: logFile.Name()}
	s.workers.Go(func() { s.runJob(operation, cmd, logFile) })
	return nil
}

type downloadWriter struct{ service *AppService }

func (w *downloadWriter) Write(p []byte) (int, error) {
	s := w.service
	s.mu.Lock()
	defer s.mu.Unlock()
	s.download.Output += string(p)
	const tailLimit = 16 * 1024
	if len(s.download.Output) > tailLimit {
		s.download.Output = s.download.Output[len(s.download.Output)-tailLimit:]
	}
	if s.active != nil && s.active.State == "Downloading" && processingLine.MatchString(s.download.Output) {
		s.active.State = "Processing"
	}
	return len(p), nil
}

func (s *AppService) runJob(operation string, cmd *exec.Cmd, logFile *os.File) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	writer := io.MultiWriter(&downloadWriter{service: s}, logFile)
	cmd.Stdout, cmd.Stderr = writer, writer
	err := cmd.Run()
	if err == nil && operation == "update" {
		version, versionErr := s.readYTDLPVersion()
		if versionErr != nil {
			err = fmt.Errorf("update finished but version verification failed: %w", versionErr)
		} else {
			_, err = fmt.Fprintf(writer, "\nInstalled yt-dlp version: %s\n", version)
		}
	}
	closeErr := logFile.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	active := ""
	if closeErr != nil {
		active = filepath.Base(logFile.Name())
	}
	if rotationErr := applogs.Rotate(s.base, active); rotationErr != nil {
		log.Printf("log rotation: %v", rotationErr)
	}
	if err != nil {
		s.download.State = "failed"
		s.download.Error = fmt.Sprintf("yt-dlp: %v", err)
	} else if closeErr != nil {
		s.download.State = "failed"
		s.download.Error = fmt.Sprintf("log: %v", closeErr)
	} else {
		s.download.State = "done"
	}
}

// NewService creates the application service rooted at the installation directory.
func NewService(base string) *AppService {
	return &AppService{base: base}
}
