package worker

import (
	"context"
	"log"
	"os"
	"time"
)

const sweepInterval = 5 * time.Minute

// Sweeper periodically removes output files whose Redis job keys have expired.
// Since jobs have a 30-minute TTL in Redis, we use that as the authority:
// if a file exists on disk but the Redis key is gone, the file is stale.
type Sweeper struct {
	outputDir string
	checkKey  func(ctx context.Context, jobID string) (bool, error)
}

func NewSweeper(outputDir string, checkKey func(ctx context.Context, jobID string) (bool, error)) *Sweeper {
	return &Sweeper{outputDir: outputDir, checkKey: checkKey}
}

// Run blocks until ctx is cancelled, sweeping every 5 minutes.
func (s *Sweeper) Run(ctx context.Context) {
	log.Println("[sweeper] started")
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Println("[sweeper] shutting down")
			return
		case <-ticker.C:
			s.sweep(ctx)
		}
	}
}

func (s *Sweeper) sweep(ctx context.Context) {
	entries, err := os.ReadDir(s.outputDir)
	if err != nil {
		log.Printf("[sweeper] readdir %s: %v", s.outputDir, err)
		return
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		// File name format: <jobID>.<ext> — extract jobID as the stem.
		name := e.Name()
		jobID := stemOf(name)
		if jobID == "" {
			continue
		}
		exists, err := s.checkKey(ctx, jobID)
		if err != nil {
			log.Printf("[sweeper] checkKey %s: %v", jobID, err)
			continue
		}
		if !exists {
			path := s.outputDir + "/" + name
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				log.Printf("[sweeper] remove %s: %v", path, err)
			} else {
				removed++
			}
		}
	}
	if removed > 0 {
		log.Printf("[sweeper] removed %d expired output files", removed)
	}
}

// stemOf returns the part of a filename before the first dot.
func stemOf(name string) string {
	for i, c := range name {
		if c == '.' {
			return name[:i]
		}
	}
	return name
}
