package tests

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"ytdlp-minimal/internal/app"
	"ytdlp-minimal/internal/app/metadata"

	"golang.org/x/sys/windows"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "queue-child":
			time.Sleep(time.Minute)
			os.Exit(0)
		case "--ignore-config":
			os.Exit(fakeDownload())
		}
	}
	os.Exit(m.Run())
}

func fakeDownload() int {
	url := os.Args[len(os.Args)-1]
	if len(os.Args) > 3 && os.Args[3] == "--simulate" {
		fmt.Fprintln(os.Stderr, "WARNING: fixture diagnostic")
		switch filepath.Base(url) {
		case "title-error":
			return 2
		case "title-slow":
			_ = os.WriteFile("title.pid", []byte(strconv.Itoa(os.Getpid())), 0600)
			time.Sleep(time.Minute)
		}
		fmt.Println(`"日本語 — Название"`)
		return 0
	}
	if strings.HasSuffix(url, "/fail") {
		return 2
	}
	if strings.HasSuffix(url, "/download") || strings.HasSuffix(url, "/processing") {
		_ = os.WriteFile("partial.part", []byte("partial"), 0600)
		child := exec.Command(os.Args[0], "queue-child")
		if ffmpeg := os.Getenv("YTDLP_TEST_FFMPEG"); ffmpeg != "" && strings.HasSuffix(url, "/processing") {
			child = exec.Command(ffmpeg, "-nostdin", "-re", "-f", "lavfi", "-i", "sine=frequency=440", "-f", "null", "-")
		}
		if child.Start() != nil {
			return 3
		}
		if strings.HasSuffix(url, "/processing") {
			fmt.Println("[Merger] Processing")
		}
		fmt.Printf("child=%d\n", child.Process.Pid)
		_ = child.Wait()
		return 4
	}
	path, _ := filepath.Abs(filepath.Base(url) + ".mp4")
	if os.WriteFile(path, []byte("complete"), 0600) != nil {
		return 5
	}
	for i, arg := range os.Args {
		if arg == "--print-to-file" {
			if os.WriteFile(os.Args[i+2], []byte(strconv.Quote(path)), 0600) != nil {
				return 6
			}
			return 0
		}
	}
	return 7
}

func TestQueueWindows(t *testing.T) {
	base := t.TempDir()
	tools := filepath.Join(base, "data", "tools")
	if err := os.MkdirAll(tools, 0755); err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"yt-dlp.exe", "ffmpeg.exe", "ffprobe.exe"} {
		if err := os.WriteFile(filepath.Join(tools, name), exe, 0700); err != nil {
			t.Fatal(err)
		}
	}
	s := app.NewService(base)
	defer s.ServiceShutdown()
	add := func(path string) {
		t.Helper()
		if err := s.StartDownload("https://example.test/"+path, "1080", "mp4"); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(predicate func(app.QueueStatus) bool) app.QueueStatus {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			status := s.GetQueue()
			if predicate(status) {
				return status
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("condition timed out: %+v", s.GetQueue())
		return app.QueueStatus{}
	}
	childHandle := func(state string) windows.Handle {
		t.Helper()
		status := wait(func(q app.QueueStatus) bool {
			return q.Active != nil && q.Active.State == state && strings.Contains(q.Activity.Output, "child=")
		})
		value := strings.TrimSpace(strings.Split(status.Activity.Output, "child=")[1])
		pid, err := strconv.Atoi(value)
		if err != nil {
			t.Fatal(err)
		}
		handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { windows.CloseHandle(handle) })
		return handle
	}
	assertStopped := func(handle windows.Handle) {
		t.Helper()
		result, err := windows.WaitForSingleObject(handle, 0)
		if err != nil || result != windows.WAIT_OBJECT_0 {
			t.Fatalf("child still running: %v %v", result, err)
		}
	}
	add("download")
	child := childHandle("Downloading")
	wait(func(q app.QueueStatus) bool {
		return q.Active != nil && q.Active.Title == "日本語 — Название" && !q.Active.TitlePending
	})
	add("title-error")
	q := wait(func(q app.QueueStatus) bool { return len(q.Waiting) == 1 && !q.Waiting[0].TitlePending })
	if q.Waiting[0].Title != "" {
		t.Fatal("failed title lookup should fall back to the URL")
	}
	if err := s.CancelDownload(q.Waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	add("title-slow")
	var titleProcess windows.Handle
	wait(func(q app.QueueStatus) bool {
		data, err := os.ReadFile(filepath.Join(tools, "title.pid"))
		if err != nil {
			return false
		}
		pid, err := strconv.Atoi(string(data))
		if err != nil {
			return false
		}
		titleProcess, err = windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		return err == nil
	})
	defer windows.CloseHandle(titleProcess)
	if err := s.CancelDownload(s.GetQueue().Waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	if result, err := windows.WaitForSingleObject(titleProcess, 8000); err != nil || result != windows.WAIT_OBJECT_0 {
		t.Fatalf("metadata process not stopped: %v %v", result, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if title := metadata.FetchTitle(ctx, tools, "https://example.test/title-slow"); title != "" || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("title timeout: %q, %v", title, ctx.Err())
	}
	add("fail")
	add("processing")
	for i := 0; i < 8; i++ {
		add(fmt.Sprintf("waiting%d", i))
	}
	if err := s.StartDownload("https://example.test/full", "best", "mp4"); err == nil {
		t.Fatal("accepted overflow")
	}
	if err := s.StartUpdate(); err == nil {
		t.Fatal("accepted update during queue")
	}
	q = s.GetQueue()
	processingID := q.Waiting[1].ID
	if err := s.CancelDownload(q.Waiting[9].ID); err != nil {
		t.Fatal(err)
	}
	if len(s.GetQueue().Waiting) != 9 {
		t.Fatal("waiting cancellation failed")
	}
	if err := s.CancelDownload(q.Active.ID); err != nil {
		t.Fatal(err)
	}
	processing := childHandle("Processing")
	assertStopped(child)
	q = s.GetQueue()
	if q.Active.ID != processingID || q.Last == nil || q.Last.State != "Failed" {
		t.Fatalf("bad FIFO transition: %+v", q)
	}
	s.ClearQueue()
	add("success")
	if err := s.CancelDownload(q.Active.ID); err != nil {
		t.Fatal(err)
	}
	wait(func(q app.QueueStatus) bool { return q.Active == nil })
	assertStopped(processing)
	entries, err := os.ReadDir(filepath.Join(base, "Downloads"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "success.mp4" {
		t.Fatalf("unexpected downloads: %v %v", entries, err)
	}
	add("processing")
	closing := childHandle("Processing")
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	assertStopped(closing)
	if q := s.GetQueue(); q.Active != nil || q.Last.State != "Cancelled" {
		t.Fatalf("bad shutdown: %+v", q)
	}
}
