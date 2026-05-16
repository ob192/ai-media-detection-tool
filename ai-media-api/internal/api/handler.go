package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/example/ai-media-api/internal/models"
	"github.com/example/ai-media-api/internal/queue"
	"github.com/example/ai-media-api/internal/store"
)

const (
	maxUploadSize = 20 << 20 // 20 MB
)

// allowedExtensions maps lowercase file extensions to true.
var allowedExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true,
	".webp": true, ".heic": true, ".heif": true,
	".avif": true, ".tiff": true, ".tif": true, ".gif": true,
}

// Handler holds dependencies for all API routes.
type Handler struct {
	store     *store.RedisStore
	uploadDir string
	outputDir string
	baseURL   string
}

func NewHandler(s *store.RedisStore, uploadDir, outputDir, baseURL string) *Handler {
	return &Handler{store: s, uploadDir: uploadDir, outputDir: outputDir, baseURL: baseURL}
}

// RegisterRoutes attaches all routes to the gin engine.
func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.POST("/jobs", h.createJob)
	r.GET("/jobs/:id", h.getJob)
	r.GET("/jobs/:id/download", h.downloadJob)
}

// ---------------------------------------------------------------------------
// POST /jobs
// ---------------------------------------------------------------------------

// createJob godoc
//
//	@Summary		Submit a new job
//	@Description	Upload an image file and choose whether to detect AI metadata or clean it.
//	@Description	Returns a job ID to use for polling. Jobs are processed sequentially per
//	@Description	pipeline; detect and clean workers run simultaneously on independent queues.
//	@Tags			jobs
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			type	formData	string	true	"Job type"	Enums(detect, clean)
//	@Param			file	formData	file	true	"Image file (max 20 MB). Formats: PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF, GIF"
//	@Success		202	{object}	models.CreateJobResponse	"Job accepted and enqueued"
//	@Failure		400	{object}	models.ErrorResponse		"Invalid type, unsupported extension, or file too large"
//	@Failure		500	{object}	models.ErrorResponse		"Storage or enqueue failure"
//	@Router			/jobs [post]
func (h *Handler) createJob(c *gin.Context) {
	// Enforce upload size limit before parsing the multipart form.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadSize)

	jobTypeRaw := c.PostForm("type")
	jobType := models.JobType(jobTypeRaw)
	if jobType != models.JobTypeDetect && jobType != models.JobTypeClean {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{Error: `field "type" must be "detect" or "clean"`})
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{Error: "missing or unreadable file field"})
		return
	}
	defer file.Close()

	ext := filepath.Ext(header.Filename)
	if !allowedExtensions[ext] {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{
			Error: fmt.Sprintf("unsupported file extension %q; allowed: png, jpg, jpeg, webp, heic, heif, avif, tiff, gif", ext),
		})
		return
	}

	// Generate UUID v7 job ID.
	id, err := uuid.NewV7()
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to generate job ID"})
		return
	}
	jobID := id.String()

	// Save uploaded file to disk.
	inputPath := filepath.Join(h.uploadDir, jobID+ext)
	if err := saveUpload(file, inputPath); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to save uploaded file"})
		return
	}

	// Determine output path for clean jobs.
	outputPath := ""
	if jobType == models.JobTypeClean {
		outputPath = filepath.Join(h.outputDir, jobID+ext)
	}

	job := &models.Job{
		ID:         jobID,
		Type:       jobType,
		Status:     models.JobStatusPending,
		InputPath:  inputPath,
		OutputPath: outputPath,
		CreatedAt:  time.Now().UTC(),
	}

	ctx := c.Request.Context()
	if err := h.store.SaveJob(ctx, job); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to persist job"})
		return
	}

	// Enqueue.
	q := queueForType(jobType)
	if err := h.store.Enqueue(ctx, q, jobID); err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to enqueue job"})
		return
	}

	c.JSON(http.StatusAccepted, models.CreateJobResponse{JobID: jobID})
}

// ---------------------------------------------------------------------------
// GET /jobs/:id
// ---------------------------------------------------------------------------

// getJob godoc
//
//	@Summary		Poll job status
//	@Description	Returns the current state of a job. Poll this endpoint until status is "done" or "failed".
//	@Description
//	@Description	**While pending:** response includes `position` (1-based place in queue) and
//	@Description	`eta_seconds` (position × fixed cost per job type: detect=2 s, clean=3 s).
//	@Description
//	@Description	**When done:** response includes `result` — the full detector JSON for detect jobs,
//	@Description	or the CleanReport JSON for clean jobs — and a `download_url` for clean jobs.
//	@Description
//	@Description	Jobs and results expire after **30 minutes** and return 404 thereafter.
//	@Tags			jobs
//	@Produce		json
//	@Param			id	path		string				true	"Job UUID v7 returned by POST /jobs"
//	@Success		200	{object}	models.JobResponse	"Job record (shape varies by status)"
//	@Failure		404	{object}	models.ErrorResponse	"Job not found or expired"
//	@Failure		500	{object}	models.ErrorResponse	"Internal error fetching job"
//	@Router			/jobs/{id} [get]
func (h *Handler) getJob(c *gin.Context) {
	jobID := c.Param("id")
	ctx := c.Request.Context()

	job, err := h.store.GetJob(ctx, jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to fetch job"})
		return
	}
	if job == nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{Error: "job not found or expired"})
		return
	}

	resp := h.buildResponse(ctx, job)
	c.JSON(http.StatusOK, resp)
}

// ---------------------------------------------------------------------------
// GET /jobs/:id/download
// ---------------------------------------------------------------------------

// downloadJob godoc
//
//	@Summary		Download cleaned file
//	@Description	Returns the cleaned image as a binary file attachment.
//	@Description	Only available for `clean` jobs in `done` status.
//	@Description	The cleaned file is retained for 30 minutes after job creation.
//	@Tags			jobs
//	@Produce		application/octet-stream
//	@Param			id	path	string	true	"Job UUID v7"
//	@Success		200	"Cleaned image binary — Content-Disposition: attachment; filename=cleaned.<ext>"
//	@Failure		400	{object}	models.ErrorResponse		"Job is not a clean job"
//	@Failure		404	{object}	models.ErrorResponse		"Job not found or expired"
//	@Failure		409	{object}	models.ConflictResponse		"Job is not done yet"
//	@Failure		500	{object}	models.ErrorResponse		"Internal error"
//	@Router			/jobs/{id}/download [get]
func (h *Handler) downloadJob(c *gin.Context) {
	jobID := c.Param("id")
	ctx := c.Request.Context()

	job, err := h.store.GetJob(ctx, jobID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "failed to fetch job"})
		return
	}
	if job == nil {
		c.JSON(http.StatusNotFound, models.ErrorResponse{Error: "job not found or expired"})
		return
	}
	if job.Type != models.JobTypeClean {
		c.JSON(http.StatusBadRequest, models.ErrorResponse{Error: "download is only available for clean jobs"})
		return
	}
	if job.Status != models.JobStatusDone {
		c.JSON(http.StatusConflict, models.ConflictResponse{
			Error:  "job is not done yet",
			Status: string(job.Status),
		})
		return
	}
	if job.OutputPath == "" {
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{Error: "output path missing"})
		return
	}

	ext := filepath.Ext(job.OutputPath)
	filename := "cleaned" + ext
	c.FileAttachment(job.OutputPath, filename)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func (h *Handler) buildResponse(ctx context.Context, job *models.Job) models.JobResponse {
	resp := models.JobResponse{
		ID:        job.ID,
		Type:      job.Type,
		Status:    job.Status,
		Error:     job.Error,
		CreatedAt: job.CreatedAt,
	}

	switch job.Status {
	case models.JobStatusPending:
		q := queueForType(job.Type)
		pos, _ := h.store.JobPosition(ctx, q, job.ID)
		resp.Position = pos
		resp.ETASeconds = pos * models.ETASeconds(job.Type)

	case models.JobStatusDone:
		result, _ := h.store.GetResult(ctx, job.ID)
		if result != nil {
			resp.Result = result
		}
		if job.Type == models.JobTypeClean && job.OutputPath != "" {
			resp.DownloadURL = fmt.Sprintf("%s/jobs/%s/download", h.baseURL, job.ID)
		}
	}

	return resp
}

func queueForType(t models.JobType) string {
	if t == models.JobTypeClean {
		return queue.CleanQueue
	}
	return queue.DetectQueue
}

func saveUpload(src interface{ Read([]byte) (int, error) }, dst string) error {
	buf := make([]byte, 32*1024)
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return readErr
		}
	}
	return nil
}
