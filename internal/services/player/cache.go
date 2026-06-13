// internal/services/player/cache.go
package player

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// PlayerCache manages caching for player data
type PlayerCache struct {
	redisClient *redis.Client
	localCache  *sync.Map
	config      *CacheConfig
	stats       *CacheStats
	mu          sync.RWMutex
}

// CacheConfig holds configuration for the player cache
type CacheConfig struct {
	// Redis configuration
	RedisTTL            time.Duration // How long to keep data in Redis
	RedisPrefix         string        // Prefix for Redis keys
	
	// Local cache configuration
	EnableLocalCache    bool          // Enable in-memory cache
	LocalTTL            time.Duration // How long to keep data in local cache
	LocalMaxSize        int           // Maximum number of items in local cache
	LocalCleanupInterval time.Duration // How often to clean up expired local cache entries
	
	// Cache strategies
	CacheWarmup         bool          // Preload frequently accessed data
	WriteThrough        bool          // Write to cache on every update
	CacheNullValues     bool          // Cache null/not found results
	NullValueTTL        time.Duration // TTL for null value cache entries
	
	// Performance
	EnableCompression   bool          // Compress cached data
	AsyncUpdate         bool          // Update cache asynchronously
	BatchSize           int           // Batch size for bulk operations
}

// CacheStats tracks cache performance metrics
type CacheStats struct {
	Hits              int64         `json:"hits"`
	Misses            int64         `json:"misses"`
	LocalHits         int64         `json:"local_hits"`
	RedisHits         int64         `json:"redis_hits"`
	Errors            int64         `json:"errors"`
	Evictions         int64         `json:"evictions"`
	AverageLatency    time.Duration `json:"average_latency"`
	LastCleanup       time.Time     `json:"last_cleanup"`
	mu                sync.RWMutex
}

// CacheEntry represents a cached player data entry
type CacheEntry struct {
	Key        string          `json:"key"`
	Value      json.RawMessage `json:"value"`
	ExpiresAt  time.Time       `json:"expires_at"`
	CachedAt   time.Time       `json:"cached_at"`
	LastAccess time.Time       `json:"last_access"`
	AccessCount int64          `json:"access_count"`
	IsNull     bool            `json:"is_null"`
}

// PlayerData represents cached player information
type PlayerData struct {
	PlayerID   string                 `json:"player_id"`
	Username   string                 `json:"username"`
	Level      int                    `json:"level"`
	HP         int                    `json:"hp"`
	Mana       int                    `json:"mana"`
	Position   map[string]float64     `json:"position"`
	LastActive time.Time              `json:"last_active"`
	Metadata   map[string]interface{} `json:"metadata"`
}

// DefaultCacheConfig returns default cache configuration
func DefaultCacheConfig() *CacheConfig {
	return &CacheConfig{
		RedisTTL:             1 * time.Hour,
		RedisPrefix:          "player:",
		EnableLocalCache:     true,
		LocalTTL:             5 * time.Minute,
		LocalMaxSize:         10000,
		LocalCleanupInterval: 10 * time.Minute,
		CacheWarmup:          true,
		WriteThrough:         true,
		CacheNullValues:      true,
		NullValueTTL:         5 * time.Minute,
		EnableCompression:    false,
		AsyncUpdate:          true,
		BatchSize:            100,
	}
}

// NewPlayerCache creates a new player cache instance
func NewPlayerCache(redisClient *redis.Client, config *CacheConfig) *PlayerCache {
	if config == nil {
		config = DefaultCacheConfig()
	}
	
	cache := &PlayerCache{
		redisClient: redisClient,
		localCache:  &sync.Map{},
		config:      config,
		stats:       &CacheStats{},
	}
	
	// Start cleanup routine if local cache is enabled
	if config.EnableLocalCache {
		go cache.cleanupExpiredEntries()
	}
	
	// Start stats reporter
	go cache.reportStats()
	
	return cache
}

// Get retrieves a player from cache
func (pc *PlayerCache) Get(ctx context.Context, playerID string) (*PlayerData, error) {
	startTime := time.Now()
	defer func() {
		pc.updateLatency(time.Since(startTime))
	}()
	
	key := pc.buildKey(playerID)
	
	// Try local cache first
	if pc.config.EnableLocalCache {
		if entry, found := pc.localCache.Load(key); found {
			cacheEntry := entry.(*CacheEntry)
			
			// Check if expired
			if time.Now().Before(cacheEntry.ExpiresAt) {
				pc.recordHit(true)
				cacheEntry.LastAccess = time.Now()
				cacheEntry.AccessCount++
				
				if cacheEntry.IsNull {
					return nil, nil
				}
				
				var playerData PlayerData
				if err := json.Unmarshal(cacheEntry.Value, &playerData); err != nil {
					pc.recordError()
					return nil, err
				}
				return &playerData, nil
			}
			
			// Entry expired, remove it
			pc.localCache.Delete(key)
			pc.stats.mu.Lock()
			pc.stats.Evictions++
			pc.stats.mu.Unlock()
		}
	}
	
	// Try Redis cache
	playerJSON, err := pc.redisClient.Get(ctx, key).Result()
	if err == nil {
		pc.recordHit(false)
		
		var playerData PlayerData
		if err := json.Unmarshal([]byte(playerJSON), &playerData); err != nil {
			pc.recordError()
			return nil, err
		}
		
		// Store in local cache if enabled
		if pc.config.EnableLocalCache {
			pc.setLocalCache(key, playerJSON, false)
		}
		
		return &playerData, nil
	}
	
	// Cache miss
	pc.recordMiss()
	return nil, nil
}

// Set stores a player in cache
func (pc *PlayerCache) Set(ctx context.Context, playerData *PlayerData) error {
	key := pc.buildKey(playerData.PlayerID)
	
	playerJSON, err := json.Marshal(playerData)
	if err != nil {
		pc.recordError()
		return err
	}
	
	// Store in Redis
	if err := pc.redisClient.Set(ctx, key, playerJSON, pc.config.RedisTTL).Err(); err != nil {
		pc.recordError()
		return err
	}
	
	// Store in local cache if enabled
	if pc.config.EnableLocalCache {
		pc.setLocalCache(key, playerJSON, false)
	}
	
	return nil
}

// SetBatch stores multiple players in cache in batch
func (pc *PlayerCache) SetBatch(ctx context.Context, players []*PlayerData) error {
	if len(players) == 0 {
		return nil
	}
	
	pipe := pc.redisClient.Pipeline()
	
	for _, player := range players {
		key := pc.buildKey(player.PlayerID)
		playerJSON, err := json.Marshal(player)
		if err != nil {
			continue
		}
		pipe.Set(ctx, key, playerJSON, pc.config.RedisTTL)
	}
	
	_, err := pipe.Exec(ctx)
	if err != nil {
		pc.recordError()
		return err
	}
	
	// Store in local cache
	if pc.config.EnableLocalCache {
		for _, player := range players {
			key := pc.buildKey(player.PlayerID)
			playerJSON, _ := json.Marshal(player)
			pc.setLocalCache(key, playerJSON, false)
		}
	}
	
	return nil
}

// Delete removes a player from cache
func (pc *PlayerCache) Delete(ctx context.Context, playerID string) error {
	key := pc.buildKey(playerID)
	
	// Remove from Redis
	if err := pc.redisClient.Del(ctx, key).Err(); err != nil {
		pc.recordError()
		return err
	}
	
	// Remove from local cache
	if pc.config.EnableLocalCache {
		pc.localCache.Delete(key)
	}
	
	return nil
}

// DeleteBatch removes multiple players from cache
func (pc *PlayerCache) DeleteBatch(ctx context.Context, playerIDs []string) error {
	if len(playerIDs) == 0 {
		return nil
	}
	
	pipe := pc.redisClient.Pipeline()
	
	for _, playerID := range playerIDs {
		key := pc.buildKey(playerID)
		pipe.Del(ctx, key)
	}
	
	_, err := pipe.Exec(ctx)
	if err != nil {
		pc.recordError()
		return err
	}
	
	// Remove from local cache
	if pc.config.EnableLocalCache {
		for _, playerID := range playerIDs {
			key := pc.buildKey(playerID)
			pc.localCache.Delete(key)
		}
	}
	
	return nil
}

// GetOrFetch retrieves from cache or fetches using provided function
func (pc *PlayerCache) GetOrFetch(ctx context.Context, playerID string, fetcher func() (*PlayerData, error)) (*PlayerData, error) {
	// Try to get from cache
	player, err := pc.Get(ctx, playerID)
	if err == nil && player != nil {
		return player, nil
	}
	
	// Fetch using provided function
	player, err = fetcher()
	if err != nil {
		return nil, err
	}
	
	// Store in cache if found
	if player != nil {
		if pc.config.WriteThrough {
			pc.Set(ctx, player)
		} else if pc.config.AsyncUpdate {
			go pc.Set(context.Background(), player)
		}
	} else if pc.config.CacheNullValues {
		// Cache null value to prevent cache penetration
		pc.setNullValue(ctx, playerID)
	}
	
	return player, nil
}

// GetMultiple retrieves multiple players from cache
func (pc *PlayerCache) GetMultiple(ctx context.Context, playerIDs []string) (map[string]*PlayerData, error) {
	result := make(map[string]*PlayerData)
	missed := []string{}
	
	// Try to get from cache first
	for _, playerID := range playerIDs {
		player, err := pc.Get(ctx, playerID)
		if err == nil && player != nil {
			result[playerID] = player
		} else {
			missed = append(missed, playerID)
		}
	}
	
	// For missed players, we would need to fetch from DB
	// This is handled by the caller
	
	return result, nil
}

// WarmupCache preloads frequently accessed players into cache
func (pc *PlayerCache) WarmupCache(ctx context.Context, playerIDs []string) error {
	if !pc.config.CacheWarmup {
		return nil
	}
	
	// Process in batches
	for i := 0; i < len(playerIDs); i += pc.config.BatchSize {
		end := i + pc.config.BatchSize
		if end > len(playerIDs) {
			end = len(playerIDs)
		}
		
		batch := playerIDs[i:end]
		// Note: This would typically fetch from database
		// For now, we'll just mark them as warmed up
	}
	
	return nil
}

// InvalidatePattern invalidates all cache keys matching a pattern
func (pc *PlayerCache) InvalidatePattern(ctx context.Context, pattern string) error {
	keys, err := pc.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return err
	}
	
	if len(keys) > 0 {
		if err := pc.redisClient.Del(ctx, keys...).Err(); err != nil {
			return err
		}
	}
	
	// Invalidate local cache entries matching pattern
	if pc.config.EnableLocalCache {
		pc.localCache.Range(func(key, value interface{}) bool {
			if keyStr, ok := key.(string); ok {
				if matchPattern(keyStr, pattern) {
					pc.localCache.Delete(key)
				}
			}
			return true
		})
	}
	
	return nil
}

// GetStats returns cache statistics
func (pc *PlayerCache) GetStats() *CacheStats {
	pc.stats.mu.RLock()
	defer pc.stats.mu.RUnlock()
	
	statsCopy := &CacheStats{
		Hits:           pc.stats.Hits,
		Misses:         pc.stats.Misses,
		LocalHits:      pc.stats.LocalHits,
		RedisHits:      pc.stats.RedisHits,
		Errors:         pc.stats.Errors,
		Evictions:      pc.stats.Evictions,
		AverageLatency: pc.stats.AverageLatency,
		LastCleanup:    pc.stats.LastCleanup,
	}
	
	return statsCopy
}

// Clear clears all cache entries
func (pc *PlayerCache) Clear(ctx context.Context) error {
	// Clear Redis cache
	pattern := pc.config.RedisPrefix + "*"
	keys, err := pc.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return err
	}
	
	if len(keys) > 0 {
		if err := pc.redisClient.Del(ctx, keys...).Err(); err != nil {
			return err
		}
	}
	
	// Clear local cache
	if pc.config.EnableLocalCache {
		pc.localCache = &sync.Map{}
	}
	
	return nil
}

// ========== PRIVATE HELPER METHODS ==========

// buildKey builds the Redis key for a player
func (pc *PlayerCache) buildKey(playerID string) string {
	return pc.config.RedisPrefix + playerID
}

// setLocalCache stores an entry in local cache
func (pc *PlayerCache) setLocalCache(key string, value []byte, isNull bool) {
	// Check cache size and evict if needed
	if pc.shouldEvict() {
		pc.evictOldest()
	}
	
	entry := &CacheEntry{
		Key:        key,
		Value:      value,
		ExpiresAt:  time.Now().Add(pc.config.LocalTTL),
		CachedAt:   time.Now(),
		LastAccess: time.Now(),
		AccessCount: 1,
		IsNull:     isNull,
	}
	
	pc.localCache.Store(key, entry)
}

// setNullValue caches a null value to prevent cache penetration
func (pc *PlayerCache) setNullValue(ctx context.Context, playerID string) {
	key := pc.buildKey(playerID)
	nullJSON, _ := json.Marshal(map[string]interface{}{"null": true})
	
	pc.redisClient.Set(ctx, key, nullJSON, pc.config.NullValueTTL)
	
	if pc.config.EnableLocalCache {
		pc.setLocalCache(key, nullJSON, true)
	}
}

// shouldEvict checks if cache needs eviction
func (pc *PlayerCache) shouldEvict() bool {
	count := 0
	pc.localCache.Range(func(key, value interface{}) bool {
		count++
		return true
	})
	return count >= pc.config.LocalMaxSize
}

// evictOldest removes the oldest accessed entry from local cache
func (pc *PlayerCache) evictOldest() {
	var oldestKey interface{}
	var oldestTime time.Time
	first := true
	
	pc.localCache.Range(func(key, value interface{}) bool {
		entry := value.(*CacheEntry)
		if first || entry.LastAccess.Before(oldestTime) {
			oldestKey = key
			oldestTime = entry.LastAccess
			first = false
		}
		return true
	})
	
	if oldestKey != nil {
		pc.localCache.Delete(oldestKey)
		pc.stats.mu.Lock()
		pc.stats.Evictions++
		pc.stats.mu.Unlock()
	}
}

// cleanupExpiredEntries removes expired entries from local cache
func (pc *PlayerCache) cleanupExpiredEntries() {
	ticker := time.NewTicker(pc.config.LocalCleanupInterval)
	defer ticker.Stop()
	
	for range ticker.C {
		now := time.Now()
		cleaned := 0
		
		pc.localCache.Range(func(key, value interface{}) bool {
			entry := value.(*CacheEntry)
			if now.After(entry.ExpiresAt) {
				pc.localCache.Delete(key)
				cleaned++
			}
			return true
		})
		
		if cleaned > 0 {
			pc.stats.mu.Lock()
			pc.stats.Evictions += int64(cleaned)
			pc.stats.LastCleanup = now
			pc.stats.mu.Unlock()
		}
	}
}

// recordHit records a cache hit
func (pc *PlayerCache) recordHit(isLocal bool) {
	pc.stats.mu.Lock()
	defer pc.stats.mu.Unlock()
	
	pc.stats.Hits++
	if isLocal {
		pc.stats.LocalHits++
	} else {
		pc.stats.RedisHits++
	}
}

// recordMiss records a cache miss
func (pc *PlayerCache) recordMiss() {
	pc.stats.mu.Lock()
	defer pc.stats.mu.Unlock()
	pc.stats.Misses++
}

// recordError records a cache error
func (pc *PlayerCache) recordError() {
	pc.stats.mu.Lock()
	defer pc.stats.mu.Unlock()
	pc.stats.Errors++
}

// updateLatency updates average latency
func (pc *PlayerCache) updateLatency(latency time.Duration) {
	pc.stats.mu.Lock()
	defer pc.stats.mu.Unlock()
	
	// Exponential moving average
	alpha := 0.1
	pc.stats.AverageLatency = time.Duration(float64(pc.stats.AverageLatency)*(1-alpha) + float64(latency)*alpha)
}

// reportStats periodically reports cache statistics
func (pc *PlayerCache) reportStats() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	
	for range ticker.C {
		stats := pc.GetStats()
		// Log stats
		fmt.Printf("Cache Stats - Hits: %d, Misses: %d, Local Hits: %d, Redis Hits: %d, Errors: %d, Avg Latency: %v\n",
			stats.Hits, stats.Misses, stats.LocalHits, stats.RedisHits, stats.Errors, stats.AverageLatency)
	}
}

// matchPattern checks if a string matches a simple wildcard pattern
func matchPattern(str, pattern string) bool {
	// Simple wildcard matching (*)
	if pattern == "*" {
		return true
	}
	
	if len(pattern) > 1 && pattern[len(pattern)-1] == '*' {
		prefix := pattern[:len(pattern)-1]
		return len(str) >= len(prefix) && str[:len(prefix)] == prefix
	}
	
	return str == pattern
}

// ========== ADVANCED CACHE OPERATIONS ==========

// Refresh refreshes a cache entry (extends TTL)
func (pc *PlayerCache) Refresh(ctx context.Context, playerID string) error {
	key := pc.buildKey(playerID)
	
	// Refresh Redis TTL
	if err := pc.redisClient.Expire(ctx, key, pc.config.RedisTTL).Err(); err != nil {
		return err
	}
	
	// Refresh local cache
	if pc.config.EnableLocalCache {
		if entry, found := pc.localCache.Load(key); found {
			cacheEntry := entry.(*CacheEntry)
			cacheEntry.ExpiresAt = time.Now().Add(pc.config.LocalTTL)
			cacheEntry.LastAccess = time.Now()
		}
	}
	
	return nil
}

// Exists checks if a player exists in cache
func (pc *PlayerCache) Exists(ctx context.Context, playerID string) bool {
	key := pc.buildKey(playerID)
	
	// Check local cache first
	if pc.config.EnableLocalCache {
		if entry, found := pc.localCache.Load(key); found {
			cacheEntry := entry.(*CacheEntry)
			if time.Now().Before(cacheEntry.ExpiresAt) {
				return true
			}
		}
	}
	
	// Check Redis
	exists, err := pc.redisClient.Exists(ctx, key).Result()
	if err != nil {
		return false
	}
	
	return exists > 0
}

// GetTTL returns the remaining TTL for a cache entry
func (pc *PlayerCache) GetTTL(ctx context.Context, playerID string) time.Duration {
	key := pc.buildKey(playerID)
	ttl, err := pc.redisClient.TTL(ctx, key).Result()
	if err != nil {
		return -1
	}
	return ttl
}

// UpdatePartial updates only specific fields of a cached player
func (pc *PlayerCache) UpdatePartial(ctx context.Context, playerID string, updates map[string]interface{}) error {
	// Get existing player data
	player, err := pc.Get(ctx, playerID)
	if err != nil || player == nil {
		return fmt.Errorf("player not found in cache")
	}
	
	// Apply updates
	for key, value := range updates {
		switch key {
		case "level":
			if level, ok := value.(int); ok {
				player.Level = level
			}
		case "hp":
			if hp, ok := value.(int); ok {
				player.HP = hp
			}
		case "mana":
			if mana, ok := value.(int); ok {
				player.Mana = mana
			}
		case "position":
			if pos, ok := value.(map[string]float64); ok {
				player.Position = pos
			}
		}
	}
	
	// Store updated player
	return pc.Set(ctx, player)
}

// GetCacheSize returns the current size of the local cache
func (pc *PlayerCache) GetCacheSize() int {
	if !pc.config.EnableLocalCache {
		return 0
	}
	
	count := 0
	pc.localCache.Range(func(key, value interface{}) bool {
		count++
		return true
	})
	return count
}

// PreloadCache preloads cache with data from a slice
func (pc *PlayerCache) PreloadCache(ctx context.Context, players []*PlayerData) error {
	for _, player := range players {
		if err := pc.Set(ctx, player); err != nil {
			// Continue even if some fail
			continue
		}
	}
	return nil
}