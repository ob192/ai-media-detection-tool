package worker

import (
	"context"
	"log"
	"time"

	"github.com/example/ai-media-api/internal/models"
	"github.com/example/ai-media-api/internal/queue"
	"github.com/example/ai-media-api/internal/store"
	"github.com/example/ai-media-api/pkg/detector"
)

// DetectWorker processes jobs from the detect queue sequentially.
type DetectWorker struct {
	store *store.RedisStore
}

func NewDetectWorker(s *store.RedisStore) *DetectWorker {
	return &DetectWorker{store: s}
}

// Run blocks forever, pulling jobs from the detect queue one at a time.
func (w *DetectWorker) Run(ctx context.Context) {
	log.Println("[detect-worker] started")
	for {
		select {
		case <-ctx.Done():
			log.Println("[detect-worker] shutting down")
			return
		default:
		}

		jobID, err := w.store.Dequeue(ctx, queue.DetectQueue, 2*time.Second)
		if err != nil {
			log.Printf("[detect-worker] dequeue error: %v", err)
			continue
		}
		if jobID == "" {
			// Timeout with no job — loop and try again.
			continue
		}

		w.process(ctx, jobID)
	}
}

func (w *DetectWorker) process(ctx context.Context, jobID string) {
	job, err := w.store.GetJob(ctx, jobID)
	if err != nil || job == nil {
		log.Printf("[detect-worker] job %s not found: %v", jobID, err)
		return
	}

	// Mark as processing.
	job.Status = models.JobStatusProcessing
	if err := w.store.UpdateJob(ctx, job); err != nil {
		log.Printf("[detect-worker] update job %s: %v", jobID, err)
	}

	// Run detection.
	result := detector.Analyze(job.InputPath, 0)

	// Mark done and persist result.
	job.Status = models.JobStatusDone
	if len(result.Errors) > 0 {
		job.Status = models.JobStatusFailed
		job.Error = result.Errors[0]
	}

	if err := w.store.UpdateJob(ctx, job); err != nil {
		log.Printf("[detect-worker] update job %s done: %v", jobID, err)
	}
	if job.Status == models.JobStatusDone {
		if err := w.store.SaveResult(ctx, jobID, result); err != nil {
			log.Printf("[detect-worker] save result %s: %v", jobID, err)
		}
	}

	log.Printf("[detect-worker] job %s done: isAI=%v confidence=%s", jobID, result.IsAI, result.Confidence)
}
