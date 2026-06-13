// internal/cache/redis.go
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisClient wraps the Redis client with additional functionality
type RedisClient struct {
	client *redis.Client
	config *RedisConfig
}

// RedisConfig holds configuration for Redis connection
type RedisConfig struct {
	Host         string
	Port         int
	Password     string
	DB           int
	PoolSize     int
	MinIdleConns int
	MaxRetries   int
	DialTimeout  time.Duration
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	PoolTimeout  time.Duration
	IdleTimeout  time.Duration
}

// DefaultRedisConfig returns a default Redis configuration
func DefaultRedisConfig() *RedisConfig {
	return &RedisConfig{
		Host:         "localhost",
		Port:         6379,
		Password:     "",
		DB:           0,
		PoolSize:     10,
		MinIdleConns: 5,
		MaxRetries:   3,
		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		PoolTimeout:  4 * time.Second,
		IdleTimeout:  5 * time.Minute,
	}
}

// NewRedisClient creates a new Redis client with configuration
func NewRedisClient(config *RedisConfig) (*RedisClient, error) {
	if config == nil {
		config = DefaultRedisConfig()
	}

	// Build Redis options
	options := &redis.Options{
		Addr:         fmt.Sprintf("%s:%d", config.Host, config.Port),
		Password:     config.Password,
		DB:           config.DB,
		PoolSize:     config.PoolSize,
		MinIdleConns: config.MinIdleConns,
		MaxRetries:   config.MaxRetries,
		DialTimeout:  config.DialTimeout,
		ReadTimeout:  config.ReadTimeout,
		WriteTimeout: config.WriteTimeout,
		PoolTimeout:  config.PoolTimeout,
		IdleTimeout:  config.IdleTimeout,
	}

	// Create Redis client
	client := redis.NewClient(options)

	// Test connection
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return &RedisClient{
		client: client,
		config: config,
	}, nil
}

// GetClient returns the underlying Redis client
func (r *RedisClient) GetClient() *redis.Client {
	return r.client
}

// Close closes the Redis connection
func (r *RedisClient) Close() error {
	return r.client.Close()
}

// ========== STRING OPERATIONS ==========

// Set stores a string value in Redis
func (r *RedisClient) Set(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	return r.client.Set(ctx, key, value, expiration).Err()
}

// Get retrieves a string value from Redis
func (r *RedisClient) Get(ctx context.Context, key string) (string, error) {
	return r.client.Get(ctx, key).Result()
}

// GetSet sets a new value and returns the old value
func (r *RedisClient) GetSet(ctx context.Context, key string, value interface{}) (string, error) {
	return r.client.GetSet(ctx, key, value).Result()
}

// SetNX sets a key if it does not already exist
func (r *RedisClient) SetNX(ctx context.Context, key string, value interface{}, expiration time.Duration) (bool, error) {
	return r.client.SetNX(ctx, key, value, expiration).Result()
}

// MSet sets multiple keys to multiple values
func (r *RedisClient) MSet(ctx context.Context, values ...interface{}) error {
	return r.client.MSet(ctx, values...).Err()
}

// MGet returns the values of multiple keys
func (r *RedisClient) MGet(ctx context.Context, keys ...string) ([]interface{}, error) {
	return r.client.MGet(ctx, keys...).Result()
}

// Incr increments a key's value by 1
func (r *RedisClient) Incr(ctx context.Context, key string) (int64, error) {
	return r.client.Incr(ctx, key).Result()
}

// IncrBy increments a key's value by a specified amount
func (r *RedisClient) IncrBy(ctx context.Context, key string, value int64) (int64, error) {
	return r.client.IncrBy(ctx, key, value).Result()
}

// Decr decrements a key's value by 1
func (r *RedisClient) Decr(ctx context.Context, key string) (int64, error) {
	return r.client.Decr(ctx, key).Result()
}

// DecrBy decrements a key's value by a specified amount
func (r *RedisClient) DecrBy(ctx context.Context, key string, value int64) (int64, error) {
	return r.client.DecrBy(ctx, key, value).Result()
}

// ========== JSON OPERATIONS ==========

// SetJSON stores a JSON-serializable value in Redis
func (r *RedisClient) SetJSON(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	jsonData, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	return r.client.Set(ctx, key, jsonData, expiration).Err()
}

// GetJSON retrieves a JSON value from Redis and unmarshals it
func (r *RedisClient) GetJSON(ctx context.Context, key string, dest interface{}) error {
	jsonData, err := r.client.Get(ctx, key).Result()
	if err != nil {
		return err
	}
	
	if err := json.Unmarshal([]byte(jsonData), dest); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}
	
	return nil
}

// ========== HASH OPERATIONS ==========

// HSet sets field in the hash stored at key
func (r *RedisClient) HSet(ctx context.Context, key string, values ...interface{}) error {
	return r.client.HSet(ctx, key, values...).Err()
}

// HGet gets the value of a field in a hash
func (r *RedisClient) HGet(ctx context.Context, key, field string) (string, error) {
	return r.client.HGet(ctx, key, field).Result()
}

// HGetAll gets all fields and values from a hash
func (r *RedisClient) HGetAll(ctx context.Context, key string) (map[string]string, error) {
	return r.client.HGetAll(ctx, key).Result()
}

// HIncrBy increments a hash field by a specified amount
func (r *RedisClient) HIncrBy(ctx context.Context, key, field string, incr int64) (int64, error) {
	return r.client.HIncrBy(ctx, key, field, incr).Result()
}

// HDel deletes one or more hash fields
func (r *RedisClient) HDel(ctx context.Context, key string, fields ...string) error {
	return r.client.HDel(ctx, key, fields...).Err()
}

// HExists checks if a hash field exists
func (r *RedisClient) HExists(ctx context.Context, key, field string) (bool, error) {
	return r.client.HExists(ctx, key, field).Result()
}

// HSetJSON sets a JSON value in a hash field
func (r *RedisClient) HSetJSON(ctx context.Context, key, field string, value interface{}) error {
	jsonData, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal JSON: %w", err)
	}
	return r.client.HSet(ctx, key, field, jsonData).Err()
}

// HGetJSON retrieves a JSON value from a hash field
func (r *RedisClient) HGetJSON(ctx context.Context, key, field string, dest interface{}) error {
	jsonData, err := r.client.HGet(ctx, key, field).Result()
	if err != nil {
		return err
	}
	
	if err := json.Unmarshal([]byte(jsonData), dest); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}
	
	return nil
}

// ========== LIST OPERATIONS ==========

// LPush inserts one or more values at the head of a list
func (r *RedisClient) LPush(ctx context.Context, key string, values ...interface{}) error {
	return r.client.LPush(ctx, key, values...).Err()
}

// RPush inserts one or more values at the tail of a list
func (r *RedisClient) RPush(ctx context.Context, key string, values ...interface{}) error {
	return r.client.RPush(ctx, key, values...).Err()
}

// LPop removes and returns the first element of a list
func (r *RedisClient) LPop(ctx context.Context, key string) (string, error) {
	return r.client.LPop(ctx, key).Result()
}

// RPop removes and returns the last element of a list
func (r *RedisClient) RPop(ctx context.Context, key string) (string, error) {
	return r.client.RPop(ctx, key).Result()
}

// LRange returns a range of elements from a list
func (r *RedisClient) LRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return r.client.LRange(ctx, key, start, stop).Result()
}

// LLen returns the length of a list
func (r *RedisClient) LLen(ctx context.Context, key string) (int64, error) {
	return r.client.LLen(ctx, key).Result()
}

// LTrim trims a list to the specified range
func (r *RedisClient) LTrim(ctx context.Context, key string, start, stop int64) error {
	return r.client.LTrim(ctx, key, start, stop).Err()
}

// ========== SET OPERATIONS ==========

// SAdd adds one or more members to a set
func (r *RedisClient) SAdd(ctx context.Context, key string, members ...interface{}) error {
	return r.client.SAdd(ctx, key, members...).Err()
}

// SRem removes one or more members from a set
func (r *RedisClient) SRem(ctx context.Context, key string, members ...interface{}) error {
	return r.client.SRem(ctx, key, members...).Err()
}

// SMembers returns all members of a set
func (r *RedisClient) SMembers(ctx context.Context, key string) ([]string, error) {
	return r.client.SMembers(ctx, key).Result()
}

// SIsMember checks if a member is in a set
func (r *RedisClient) SIsMember(ctx context.Context, key string, member interface{}) (bool, error) {
	return r.client.SIsMember(ctx, key, member).Result()
}

// SCard returns the number of members in a set
func (r *RedisClient) SCard(ctx context.Context, key string) (int64, error) {
	return r.client.SCard(ctx, key).Result()
}

// SPop removes and returns one or more random members from a set
func (r *RedisClient) SPop(ctx context.Context, key string, count int64) ([]string, error) {
	return r.client.SPopN(ctx, key, count).Result()
}

// ========== SORTED SET OPERATIONS ==========

// ZAdd adds one or more members to a sorted set
func (r *RedisClient) ZAdd(ctx context.Context, key string, members ...redis.Z) error {
	return r.client.ZAdd(ctx, key, members...).Err()
}

// ZRange returns a range of members from a sorted set by index
func (r *RedisClient) ZRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return r.client.ZRange(ctx, key, start, stop).Result()
}

// ZRangeWithScores returns a range of members with scores from a sorted set by index
func (r *RedisClient) ZRangeWithScores(ctx context.Context, key string, start, stop int64) ([]redis.Z, error) {
	return r.client.ZRangeWithScores(ctx, key, start, stop).Result()
}

// ZRevRange returns a range of members from a sorted set by index in reverse order
func (r *RedisClient) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return r.client.ZRevRange(ctx, key, start, stop).Result()
}

// ZRevRangeWithScores returns a range of members with scores in reverse order
func (r *RedisClient) ZRevRangeWithScores(ctx context.Context, key string, start, stop int64) ([]redis.Z, error) {
	return r.client.ZRevRangeWithScores(ctx, key, start, stop).Result()
}

// ZRangeByScore returns a range of members from a sorted set by score
func (r *RedisClient) ZRangeByScore(ctx context.Context, key string, opt *redis.ZRangeBy) ([]string, error) {
	return r.client.ZRangeByScore(ctx, key, opt).Result()
}

// ZIncrBy increments the score of a member in a sorted set
func (r *RedisClient) ZIncrBy(ctx context.Context, key string, increment float64, member string) (float64, error) {
	return r.client.ZIncrBy(ctx, key, increment, member).Result()
}

// ZRem removes one or more members from a sorted set
func (r *RedisClient) ZRem(ctx context.Context, key string, members ...interface{}) error {
	return r.client.ZRem(ctx, key, members...).Err()
}

// ZRank returns the rank of a member in a sorted set
func (r *RedisClient) ZRank(ctx context.Context, key, member string) (int64, error) {
	return r.client.ZRank(ctx, key, member).Result()
}

// ZRevRank returns the reverse rank of a member in a sorted set
func (r *RedisClient) ZRevRank(ctx context.Context, key, member string) (int64, error) {
	return r.client.ZRevRank(ctx, key, member).Result()
}

// ZScore returns the score of a member in a sorted set
func (r *RedisClient) ZScore(ctx context.Context, key, member string) (float64, error) {
	return r.client.ZScore(ctx, key, member).Result()
}

// ZCard returns the number of members in a sorted set
func (r *RedisClient) ZCard(ctx context.Context, key string) (int64, error) {
	return r.client.ZCard(ctx, key).Result()
}

// ========== KEY OPERATIONS ==========

// Del deletes one or more keys
func (r *RedisClient) Del(ctx context.Context, keys ...string) error {
	return r.client.Del(ctx, keys...).Err()
}

// Exists checks if one or more keys exist
func (r *RedisClient) Exists(ctx context.Context, keys ...string) (int64, error) {
	return r.client.Exists(ctx, keys...).Result()
}

// Expire sets a timeout on a key
func (r *RedisClient) Expire(ctx context.Context, key string, expiration time.Duration) (bool, error) {
	return r.client.Expire(ctx, key, expiration).Result()
}

// TTL returns the remaining time to live of a key
func (r *RedisClient) TTL(ctx context.Context, key string) (time.Duration, error) {
	return r.client.TTL(ctx, key).Result()
}

// Keys returns all keys matching a pattern
func (r *RedisClient) Keys(ctx context.Context, pattern string) ([]string, error) {
	return r.client.Keys(ctx, pattern).Result()
}

// FlushDB removes all keys from the current database
func (r *RedisClient) FlushDB(ctx context.Context) error {
	return r.client.FlushDB(ctx).Err()
}

// FlushAll removes all keys from all databases
func (r *RedisClient) FlushAll(ctx context.Context) error {
	return r.client.FlushAll(ctx).Err()
}

// ========== PUB/SUB OPERATIONS ==========

// Publish sends a message to a channel
func (r *RedisClient) Publish(ctx context.Context, channel string, message interface{}) error {
	return r.client.Publish(ctx, channel, message).Err()
}

// Subscribe subscribes to one or more channels
func (r *RedisClient) Subscribe(ctx context.Context, channels ...string) *redis.PubSub {
	return r.client.Subscribe(ctx, channels...)
}

// PSubscribe subscribes to channels matching a pattern
func (r *RedisClient) PSubscribe(ctx context.Context, patterns ...string) *redis.PubSub {
	return r.client.PSubscribe(ctx, patterns...)
}

// ========== TRANSACTION OPERATIONS ==========

// Watch watches keys for conditional transactions
func (r *RedisClient) Watch(ctx context.Context, fn func(*redis.Tx) error, keys ...string) error {
	return r.client.Watch(ctx, fn, keys...)
}

// Pipeline creates a new pipeline for batch operations
func (r *RedisClient) Pipeline() redis.Pipeliner {
	return r.client.Pipeline()
}

// ========== LOCK OPERATIONS ==========

// AcquireLock attempts to acquire a distributed lock
func (r *RedisClient) AcquireLock(ctx context.Context, lockKey string, timeout time.Duration) (bool, error) {
	// Use SET NX to acquire lock
	val := fmt.Sprintf("%d", time.Now().UnixNano())
	ok, err := r.client.SetNX(ctx, lockKey, val, timeout).Result()
	if err != nil {
		return false, err
	}
	return ok, nil
}

// ReleaseLock releases a distributed lock
func (r *RedisClient) ReleaseLock(ctx context.Context, lockKey string) error {
	return r.client.Del(ctx, lockKey).Err()
}

// ========== UTILITY OPERATIONS ==========

// Ping checks the Redis connection
func (r *RedisClient) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// Info returns Redis server information
func (r *RedisClient) Info(ctx context.Context, section string) (string, error) {
	if section == "" {
		return r.client.Info(ctx).Result()
	}
	return r.client.Info(ctx, section).Result()
}

// DBSize returns the number of keys in the current database
func (r *RedisClient) DBSize(ctx context.Context) (int64, error) {
	return r.client.DBSize(ctx).Result()
}

// GetStats returns statistics about the Redis connection
func (r *RedisClient) GetStats() map[string]interface{} {
	poolStats := r.client.PoolStats()
	
	return map[string]interface{}{
		"hits":          poolStats.Hits,
		"misses":        poolStats.Misses,
		"timeouts":      poolStats.Timeouts,
		"total_conns":   poolStats.TotalConns,
		"idle_conns":    poolStats.IdleConns,
		"stale_conns":   poolStats.StaleConns,
		"config":        r.config,
	}
}

// ========== BATCH OPERATIONS ==========

// BatchGet retrieves multiple keys efficiently using pipeline
func (r *RedisClient) BatchGet(ctx context.Context, keys []string) (map[string]string, error) {
	if len(keys) == 0 {
		return make(map[string]string), nil
	}
	
	pipe := r.client.Pipeline()
	cmds := make([]*redis.StringCmd, len(keys))
	
	for i, key := range keys {
		cmds[i] = pipe.Get(ctx, key)
	}
	
	_, err := pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil, err
	}
	
	result := make(map[string]string)
	for i, cmd := range cmds {
		if val, err := cmd.Result(); err == nil {
			result[keys[i]] = val
		}
	}
	
	return result, nil
}

// BatchSet sets multiple keys with values efficiently
func (r *RedisClient) BatchSet(ctx context.Context, values map[string]interface{}) error {
	if len(values) == 0 {
		return nil
	}
	
	pipe := r.client.Pipeline()
	
	for key, value := range values {
		pipe.Set(ctx, key, value, 0)
	}
	
	_, err := pipe.Exec(ctx)
	return err
}

// ========== SESSION MANAGEMENT ==========

// SetSession stores a user session in Redis with a TTL
func (r *RedisClient) SetSession(ctx context.Context, sessionID string, userID string, sessionData interface{}, ttl time.Duration) error {
	key := fmt.Sprintf("session:%s", sessionID)
	
	// Store session data
	if err := r.SetJSON(ctx, key, sessionData, ttl); err != nil {
		return err
	}
	
	// Store mapping from user ID to session ID
	userKey := fmt.Sprintf("user:session:%s", userID)
	if err := r.Set(ctx, userKey, sessionID, ttl); err != nil {
		return err
	}
	
	return nil
}

// GetSession retrieves a user session from Redis
func (r *RedisClient) GetSession(ctx context.Context, sessionID string, dest interface{}) error {
	key := fmt.Sprintf("session:%s", sessionID)
	return r.GetJSON(ctx, key, dest)
}

// DeleteSession removes a user session from Redis
func (r *RedisClient) DeleteSession(ctx context.Context, sessionID string, userID string) error {
	sessionKey := fmt.Sprintf("session:%s", sessionID)
	userKey := fmt.Sprintf("user:session:%s", userID)
	
	pipe := r.client.Pipeline()
	pipe.Del(ctx, sessionKey)
	pipe.Del(ctx, userKey)
	
	_, err := pipe.Exec(ctx)
	return err
}

// ========== RATE LIMITING ==========

// RateLimit checks if a key has exceeded its rate limit
func (r *RedisClient) RateLimit(ctx context.Context, key string, limit int, window time.Duration) (bool, int, error) {
	// Get current count
	count, err := r.client.Get(ctx, key).Int()
	if err != nil && err != redis.Nil {
		return false, 0, err
	}
	
	if count >= limit {
		return true, count, nil
	}
	
	// Increment count
	newCount, err := r.client.Incr(ctx, key).Result()
	if err != nil {
		return false, 0, err
	}
	
	// Set expiration on first increment
	if count == 0 {
		r.client.Expire(ctx, key, window)
	}
	
	return false, int(newCount), nil
}

// ========== LEADERBOARD OPERATIONS ==========

// UpdateLeaderboard updates a player's score in a leaderboard
func (r *RedisClient) UpdateLeaderboard(ctx context.Context, leaderboardKey string, playerID string, score float64) error {
	member := &redis.Z{
		Score:  score,
		Member: playerID,
	}
	
	return r.client.ZAdd(ctx, leaderboardKey, *member).Err()
}

// GetLeaderboard returns the top N players from a leaderboard
func (r *RedisClient) GetLeaderboard(ctx context.Context, leaderboardKey string, start, stop int64) ([]redis.Z, error) {
	return r.client.ZRevRangeWithScores(ctx, leaderboardKey, start, stop).Result()
}

// GetPlayerRank returns a player's rank in a leaderboard
func (r *RedisClient) GetPlayerRank(ctx context.Context, leaderboardKey string, playerID string) (int64, error) {
	rank, err := r.client.ZRevRank(ctx, leaderboardKey, playerID).Result()
	if err == redis.Nil {
		return -1, nil
	}
	return rank + 1, err
}

// ========== QUEUE OPERATIONS ==========

// Enqueue adds an item to a queue
func (r *RedisClient) Enqueue(ctx context.Context, queueKey string, item interface{}) error {
	jsonData, err := json.Marshal(item)
	if err != nil {
		return err
	}
	
	return r.client.RPush(ctx, queueKey, jsonData).Err()
}

// Dequeue removes and returns an item from a queue
func (r *RedisClient) Dequeue(ctx context.Context, queueKey string, dest interface{}) error {
	jsonData, err := r.client.LPop(ctx, queueKey).Result()
	if err != nil {
		return err
	}
	
	return json.Unmarshal([]byte(jsonData), dest)
}

// QueueLength returns the number of items in a queue
func (r *RedisClient) QueueLength(ctx context.Context, queueKey string) (int64, error) {
	return r.client.LLen(ctx, queueKey).Result()
}

// ========== HEALTH CHECK ==========

// HealthCheck performs a health check on Redis
func (r *RedisClient) HealthCheck(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// IsConnected returns true if Redis is connected
func (r *RedisClient) IsConnected() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	
	return r.client.Ping(ctx).Err() == nil
}