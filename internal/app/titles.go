package app

import (
	"context"
	"path/filepath"
	"time"
	"ytdlp-minimal/internal/app/metadata"
)

const titleTimeout = 20 * time.Second

// refreshTitleWork is called with the service lock held. A cancelled request
// retains its slot until its process tree has exited.
func (s *AppService) refreshTitleWork() {
	var next string
	needed := false
	consider := func(job *DownloadJob) {
		if job == nil || !job.TitlePending {
			return
		}
		if job.URL == s.titleURL {
			needed = true
		}
		if next == "" {
			next = job.URL
		}
	}
	consider(s.active)
	for _, job := range s.queue {
		consider(job)
	}
	if s.cancelTitle != nil {
		if s.closing || !needed {
			s.cancelTitle()
		}
		return
	}
	if s.closing || next == "" || (s.download.Operation == "update" && s.download.State == "running") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), titleTimeout)
	s.titleURL, s.cancelTitle = next, cancel
	s.workers.Go(func() {
		title := metadata.FetchTitle(ctx, filepath.Join(s.base, "data", "tools"), next)
		s.mu.Lock()
		defer s.mu.Unlock()
		abandoned := ctx.Err() == context.Canceled
		cancel()
		s.titleURL, s.cancelTitle = "", nil
		if !abandoned {
			if title != "" {
				if s.titleCache == nil {
					s.titleCache = make(map[string]string)
				}
				s.titleCache[next] = title
			}
			apply := func(job *DownloadJob) {
				if job != nil && job.TitlePending && job.URL == next {
					job.Title, job.TitlePending = title, false
				}
			}
			apply(s.active)
			for _, job := range s.queue {
				apply(job)
			}
		}
		s.refreshTitleWork()
	})
}
