package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/example/ai-media-api/internal/models"
	"github.com/redis/go-redis/v9"
)

const (
	jobTTL       = 30 * time.Minute
	jobKeyPrefix = "job:"
)

// JobKey returns the Redis key for a job hash.
func JobKey(id string) string {
	return jobKeyPrefix + id
}

type RedisStore struct {
	client *redis.Client
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client}
}

// SaveJob persists a job to Redis with a 30-minute TTL.
func (s *RedisStore) SaveJob(ctx context.Context, job *models.Job) error {
	data, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("marshal job: %w", err)
	}
	return s.client.Set(ctx, JobKey(job.ID), data, jobTTL).Err()
}

// GetJob retrieves a job by ID.
func (s *RedisStore) GetJob(ctx context.Context, id string) (*models.Job, error) {
	data, err := s.client.Get(ctx, JobKey(id)).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get job: %w", err)
	}
	var job models.Job
	if err := json.Unmarshal(data, &job); err != nil {
		return nil, fmt.Errorf("unmarshal job: %w", err)
	}
	return &job, nil
}

// UpdateJob overwrites the job in Redis, preserving the remaining TTL.
func (s *RedisStore) UpdateJob(ctx context.Context, job *models.Job) error {
	key := JobKey(job.ID)
	// Fetch remaining TTL so we don't reset it on every status update.
	ttl, err := s.client.TTL(ctx, key).Result()
	if err != nil || ttl <= 0 {
		ttl = jobTTL
	}
	data, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("marshal job: %w", err)
	}
	return s.client.Set(ctx, key, data, ttl).Err()
}

// SaveResult stores the job result (detect JSON or clean report) separately
// with its own 30-minute TTL.
func (s *RedisStore) SaveResult(ctx context.Context, jobID string, result interface{}) error {
	data, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("marshal result: %w", err)
	}
	return s.client.Set(ctx, "result:"+jobID, data, jobTTL).Err()
}

// GetResult retrieves a raw JSON result for a job.
func (s *RedisStore) GetResult(ctx context.Context, jobID string) (json.RawMessage, error) {
	data, err := s.client.Get(ctx, "result:"+jobID).Bytes()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get result: %w", err)
	}
	return json.RawMessage(data), nil
}

// QueueLength returns the current length of a queue (number of pending jobs).
func (s *RedisStore) QueueLength(ctx context.Context, queue string) (int64, error) {
	return s.client.LLen(ctx, queue).Result()
}

// Enqueue pushes a job ID to the left of the queue list (LPUSH).
func (s *RedisStore) Enqueue(ctx context.Context, queue, jobID string) error {
	return s.client.LPush(ctx, queue, jobID).Err()
}

// Dequeue blocks until a job ID is available, popping from the right (BRPOP).
func (s *RedisStore) Dequeue(ctx context.Context, queue string, timeout time.Duration) (string, error) {
	result, err := s.client.BRPop(ctx, timeout, queue).Result()
	if err == redis.Nil {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("brpop: %w", err)
	}
	// BRPop returns [key, value].
	if len(result) < 2 {
		return "", nil
	}
	return result[1], nil
}

// JobPosition returns the 1-based position of jobID in the queue list.
// Returns 0 if not found (already dequeued or never enqueued).
func (s *RedisStore) JobPosition(ctx context.Context, queue, jobID string) (int, error) {
	// Redis LPOS returns 0-based index from the left (head).
	// We push with LPUSH (head) and pop with BRPOP (tail), so the oldest
	// job is at the tail (index len-1) and newest at head (index 0).
	// Position in processing order = len - index.
	rank, err := s.client.LPos(ctx, queue, jobID, redis.LPosArgs{}).Result()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("lpos: %w", err)
	}
	length, err := s.client.LLen(ctx, queue).Result()
	if err != nil {
		return 0, fmt.Errorf("llen: %w", err)
	}
	// rank is 0-based from head; oldest (next to process) is at index length-1.
	position := int(length) - int(rank)
	return position, nil
}
