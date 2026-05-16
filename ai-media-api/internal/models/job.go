package models

import "time"

// JobType identifies what pipeline processes the job.
type JobType string

// JobStatus is the lifecycle state of a job.
type JobStatus string

const (
	JobTypeDetect JobType = "detect"
	JobTypeClean  JobType = "clean"

	JobStatusPending    JobStatus = "pending"
	JobStatusProcessing JobStatus = "processing"
	JobStatusDone       JobStatus = "done"
	JobStatusFailed     JobStatus = "failed"
)

// ETASeconds returns the fixed per-job processing estimate for each type.
func ETASeconds(t JobType) int {
	switch t {
	case JobTypeDetect:
		return 2
	case JobTypeClean:
		return 3
	}
	return 2
}

// Job is the canonical job record persisted in Redis.
type Job struct {
	ID         string    `json:"job_id"`
	Type       JobType   `json:"type"`
	Status     JobStatus `json:"status"`
	InputPath  string    `json:"input_path,omitempty"`
	OutputPath string    `json:"output_path,omitempty"`
	Error      string    `json:"error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ---------------------------------------------------------------------------
// API response types (used by handler and referenced in swaggo annotations)
// ---------------------------------------------------------------------------

// CreateJobResponse is returned by POST /jobs on success.
type CreateJobResponse struct {
	// UUID v7 job identifier to use for polling.
	JobID string `json:"job_id" example:"019123ab-cdef-7000-8000-000000000001"`
}

// JobResponse is the polling response from GET /jobs/:id.
// Fields are conditionally populated depending on status:
//   - pending:    Position, ETASeconds
//   - done:       Result, DownloadURL (clean jobs only)
//   - failed:     Error
type JobResponse struct {
	// UUID v7 job identifier.
	ID string `json:"job_id" example:"019123ab-cdef-7000-8000-000000000001"`

	// Job type submitted at creation.
	Type JobType `json:"type" enums:"detect,clean" example:"detect"`

	// Current lifecycle state.
	Status JobStatus `json:"status" enums:"pending,processing,done,failed" example:"pending"`

	// 1-based position in the processing queue. Present only when status=pending.
	Position int `json:"position,omitempty" example:"3"`

	// Estimated seconds until processing starts (position × fixed cost per type).
	// detect=2 s/job, clean=3 s/job. Present only when status=pending.
	ETASeconds int `json:"eta_seconds,omitempty" example:"6"`

	// Full result payload. DetectResult for detect jobs, CleanResult for clean jobs.
	// Present only when status=done.
	Result interface{} `json:"result,omitempty" swaggertype:"object"`

	// URL to GET /jobs/:id/download. Present only for clean jobs when status=done.
	DownloadURL string `json:"download_url,omitempty" example:"http://localhost:8080/jobs/019123ab-.../download"`

	// Human-readable failure reason. Present only when status=failed.
	Error string `json:"error,omitempty" example:"unsupported file type: unknown"`

	// UTC timestamp of job creation.
	CreatedAt time.Time `json:"created_at" example:"2025-01-15T12:00:00Z"`
}

// ErrorResponse is the standard error envelope.
type ErrorResponse struct {
	Error string `json:"error" example:"job not found or expired"`
}

// ConflictResponse is returned by GET /jobs/:id/download when the job is not yet done.
type ConflictResponse struct {
	Error  string `json:"error" example:"job is not done yet"`
	Status string `json:"status" example:"processing"`
}
