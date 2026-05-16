package worker

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/example/ai-media-api/internal/models"
	"github.com/example/ai-media-api/internal/queue"
	"github.com/example/ai-media-api/internal/store"
	"github.com/example/ai-media-api/pkg/cleaner"
)

// CleanWorker processes jobs from the clean queue sequentially.
type CleanWorker struct {
	store *store.RedisStore
}

func NewCleanWorker(s *store.RedisStore) *CleanWorker {
	return &CleanWorker{store: s}
}

// Run blocks forever, pulling jobs from the clean queue one at a time.
func (w *CleanWorker) Run(ctx context.Context) {
	log.Println("[clean-worker] started")
	for {
		select {
		case <-ctx.Done():
			log.Println("[clean-worker] shutting down")
			return
		default:
		}

		jobID, err := w.store.Dequeue(ctx, queue.CleanQueue, 2*time.Second)
		if err != nil {
			log.Printf("[clean-worker] dequeue error: %v", err)
			continue
		}
		if jobID == "" {
			continue
		}

		w.process(ctx, jobID)
	}
}

func (w *CleanWorker) process(ctx context.Context, jobID string) {
	job, err := w.store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		log.Printf("[clean-worker] job %s not found: %v", jobID, err)
		return
	}

	job.Status = models.JobStatusProcessing
	if err := w.store.UpdateJob(ctx, job); err != nil {
		log.Printf("[clean-worker] update job %s: %v", jobID, err)
	}

	// Read input file.
	data, err := os.ReadFile(job.InputPath)
	if err != nil {
		w.fail(ctx, job, fmt.Sprintf("read input: %v", err))
		return
	}

	// Run cleaner.
	cleaned, report, err := cleaner.Clean(data, false)
	if err != nil {
		w.fail(ctx, job, fmt.Sprintf("clean: %v", err))
		return
	}

	// Write cleaned file to output path.
	if err := os.WriteFile(job.OutputPath, cleaned, 0o644); err != nil {
		w.fail(ctx, job, fmt.Sprintf("write output: %v", err))
		return
	}

	// Persist report and mark done.
	job.Status = models.JobStatusDone
	if err := w.store.UpdateJob(ctx, job); err != nil {
		log.Printf("[clean-worker] update job %s done: %v", jobID, err)
	}
	if err := w.store.SaveResult(ctx, jobID, report); err != nil {
		log.Printf("[clean-worker] save result %s: %v", jobID, err)
	}

	log.Printf("[clean-worker] job %s done: removed=%d bytesSaved=%d",
		jobID, len(report.Removed), report.BytesSaved)
}

func (w *CleanWorker) fail(ctx context.Context, job *models.Job, reason string) {
	log.Printf("[clean-worker] job %s failed: %s", job.ID, reason)
	job.Status = models.JobStatusFailed
	job.Error = reason
	_ = w.store.UpdateJob(ctx, job)
}
