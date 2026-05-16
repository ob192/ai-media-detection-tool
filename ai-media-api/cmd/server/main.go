// Package main is the entry point for the AI Media Detection API server.
//
//	@title			AI Media Detection API
//	@version		1.0.0
//	@description	REST API for detecting AI-generated images and cleaning AI metadata from image files.
//	@description
//	@description	Submit a job with POST /jobs (multipart: file + type), then poll GET /jobs/:id
//	@description	until status is "done" or "failed". For clean jobs, download the result
//	@description	with GET /jobs/:id/download.
//	@description
//	@description	**Job types**
//	@description	- `detect` — analyses the image for AI-generation signals (C2PA, XMP, EXIF, PNG text)
//	@description	- `clean` — strips AI metadata and produces a downloadable cleaned image
//	@description
//	@description	**Lifecycle:** pending → processing → done | failed
//	@description	Jobs and results expire after 30 minutes.
//
//	@contact.name	AI Media API
//
//	@host		localhost:8080
//	@BasePath	/
//	@schemes	http
package main

import (
	"context"
	"github.com/gin-contrib/cors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/example/ai-media-api/docs"
	"github.com/example/ai-media-api/internal/api"
	"github.com/example/ai-media-api/internal/store"
	"github.com/example/ai-media-api/internal/worker"
)

func main() {
	// ---------------------------------------------------------------------------
	// Config from environment (sensible defaults for local dev)
	// ---------------------------------------------------------------------------
	redisAddr := envOr("REDIS_ADDR", "localhost:6379")
	redisPass := envOr("REDIS_PASSWORD", "")
	listenAddr := envOr("LISTEN_ADDR", ":8080")
	baseURL := envOr("BASE_URL", "http://localhost:8080")
	uploadDir := envOr("UPLOAD_DIR", "/tmp/aidetect/uploads")
	outputDir := envOr("OUTPUT_DIR", "/tmp/aidetect/outputs")

	// ---------------------------------------------------------------------------
	// Directories
	// ---------------------------------------------------------------------------
	for _, dir := range []string{uploadDir, outputDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	// ---------------------------------------------------------------------------
	// Redis
	// ---------------------------------------------------------------------------
	rdb := redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: redisPass,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis ping: %v", err)
	}
	log.Printf("connected to Redis at %s", redisAddr)

	redisStore := store.NewRedisStore(rdb)

	// ---------------------------------------------------------------------------
	// Workers (run in background goroutines)
	// ---------------------------------------------------------------------------
	detectWorker := worker.NewDetectWorker(redisStore)
	cleanWorker := worker.NewCleanWorker(redisStore)

	sweeper := worker.NewSweeper(outputDir, func(ctx context.Context, jobID string) (bool, error) {
		job, err := redisStore.GetJob(ctx, jobID)
		if err != nil {
			return false, err
		}
		return job != nil, nil
	})

	go detectWorker.Run(ctx)
	go cleanWorker.Run(ctx)
	go sweeper.Run(ctx)

	// ---------------------------------------------------------------------------
	// HTTP server
	// ---------------------------------------------------------------------------
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(cors.New(cors.Config{
		AllowAllOrigins:  true,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"},
		AllowHeaders:     []string{"*"},
		ExposeHeaders:    []string{"Content-Disposition", "Content-Length", "Content-Type"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	}))

	// Swagger UI — available at /swagger/index.html
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	handler := api.NewHandler(redisStore, uploadDir, outputDir, baseURL)
	handler.RegisterRoutes(r)

	srv := &http.Server{
		Addr:         listenAddr,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Graceful shutdown on SIGINT / SIGTERM.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("listening on %s  |  docs: %s/swagger/index.html", listenAddr, baseURL)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-quit
	log.Println("shutting down...")
	cancel() // stop workers

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("server shutdown: %v", err)
	}
	log.Println("stopped")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
