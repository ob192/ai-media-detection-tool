# ai-media-api

REST API backend for AI image detection and metadata cleaning.
Built with Go + Gin + Redis queues.

## Architecture

```
POST /jobs ──► Redis queue:detect or queue:clean
                    │
          ┌─────────┴──────────┐
          ▼                    ▼
   detect-worker         clean-worker     (simultaneous, one job at a time each)
          │                    │
          └─────── Redis job store (30 min TTL) ────────────┘
                                    │
                             GET /jobs/:id   (polling)
                             GET /jobs/:id/download
```

## Quickstart

```bash
# Start Redis + API
docker compose up

# Or run locally (requires Redis on localhost:6379)
go run ./cmd/server
```

### Environment variables

| Variable        | Default                    | Description                        |
|----------------|----------------------------|------------------------------------|
| `REDIS_ADDR`   | `localhost:6379`           | Redis address                      |
| `REDIS_PASSWORD`| `""`                      | Redis password (leave empty if none)|
| `LISTEN_ADDR`  | `:8080`                    | HTTP listen address                |
| `BASE_URL`     | `http://localhost:8080`    | Public base URL (used in download_url) |
| `UPLOAD_DIR`   | `/tmp/aidetect/uploads`    | Where uploaded files are saved     |
| `OUTPUT_DIR`   | `/tmp/aidetect/outputs`    | Where cleaned files are written    |

## API Reference

### Submit a job

```
POST /jobs
Content-Type: multipart/form-data

file   <image file>         required  max 20 MB
type   "detect" | "clean"   required
```

**Response 202**
```json
{ "job_id": "019123ab-..." }
```

**Errors**
- `400` — missing/invalid `type`, unsupported file extension, file too large
- `500` — storage or enqueue failure

---

### Poll job status

```
GET /jobs/:id
```

**Response 200** — pending
```json
{
  "job_id": "019123ab-...",
  "type": "detect",
  "status": "pending",
  "position": 3,
  "eta_seconds": 6,
  "created_at": "2025-01-15T12:00:00Z"
}
```

**Response 200** — done (detect)
```json
{
  "job_id": "019123ab-...",
  "type": "detect",
  "status": "done",
  "result": {
    "file": "/tmp/aidetect/uploads/019123ab-....png",
    "is_ai": true,
    "confidence": "definite",
    "generator": "OpenAI (DALL-E / ChatGPT image)",
    "file_type": "png",
    "signals": [ ... ]
  },
  "created_at": "2025-01-15T12:00:00Z"
}
```

**Response 200** — done (clean)
```json
{
  "job_id": "019123ab-...",
  "type": "clean",
  "status": "done",
  "result": {
    "file_type": "png",
    "input_size": 204800,
    "output_size": 198400,
    "bytes_saved": 6400,
    "removed": [
      { "kind": "PNG chunk", "name": "caBX", "offset": 1024, "size": 6400, "reason": "C2PA Content Credentials (JUMBF)" }
    ]
  },
  "download_url": "http://localhost:8080/jobs/019123ab-.../download",
  "created_at": "2025-01-15T12:00:00Z"
}
```

**Response 200** — failed
```json
{
  "job_id": "019123ab-...",
  "type": "detect",
  "status": "failed",
  "error": "unsupported file type: unknown",
  "created_at": "2025-01-15T12:00:00Z"
}
```

**Errors**
- `404` — job not found or expired (TTL elapsed)

---

### Download cleaned file

```
GET /jobs/:id/download
```

Returns the cleaned image as `application/octet-stream` with
`Content-Disposition: attachment; filename="cleaned.<ext>"`.

**Errors**
- `400` — job is not a clean job
- `404` — job not found or expired
- `409` — job is not done yet

---

## Job lifecycle

```
pending → processing → done
                    ↘ failed
```

Jobs and results are stored in Redis for **30 minutes** from submission,
then silently deleted. Cleaned output files on disk are swept every
**5 minutes** using the Redis TTL as authority.

## Queue behaviour

- One detect worker processes detect jobs sequentially.
- One clean worker processes clean jobs sequentially.
- Both workers run simultaneously (independent pipelines).
- Queue: Redis `LPUSH` (enqueue) + `BRPOP` (dequeue), one list per type.
- ETA: `position × fixed_cost` (detect = 2 s/job, clean = 3 s/job).

## Supported formats

PNG, JPEG, WebP, HEIC, HEIF, AVIF, TIFF, GIF

## Building

```bash
go build -o ai-media-api ./cmd/server
```

No CGO. Pure Go standard library + Gin + go-redis.
