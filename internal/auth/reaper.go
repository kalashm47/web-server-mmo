// internal/auth/reaper.go
package auth

import (
	"context"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// SessionReaper handles cleaning up expired and dead sessions
type SessionReaper struct {
	redisClient *redis.Client
	config      *ReaperConfig
}

// ReaperConfig contains configuration for the session reaper
type ReaperConfig struct {
	// How often to run the cleanup cycle
	CleanupInterval time.Duration
	
	// How long to keep dead sessions before removal
	SessionTTL time.Duration
	
	// How long without activity to consider a session dead
	InactivityTimeout time.Duration
	
	// Maximum number of sessions to process per cycle
	BatchSize int
	
	// Whether to log cleanup actions
	EnableLogging bool
	
	// Whether to notify players before cleanup
	NotifyBeforeCleanup bool
	
	// Notification message sent to players before cleanup
	NotificationMessage string
}

// DefaultReaperConfig returns a default configuration for the reaper
func DefaultReaperConfig() *ReaperConfig {
	return &ReaperConfig{
		CleanupInterval:     5 * time.Minute,
		SessionTTL:          30 * time.Minute,
		InactivityTimeout:   15 * time.Minute,
		BatchSize:           100,
		EnableLogging:       true,
		NotifyBeforeCleanup: true,
		NotificationMessage: "Your session will expire soon due to inactivity",
	}
}

// SessionInfo represents information about an active session
type SessionInfo struct {
	SessionID   string    `json:"session_id"`
	PlayerID    string    `json:"player_id"`
	CreatedAt   time.Time `json:"created_at"`
	LastActive  time.Time `json:"last_active"`
	IPAddress   string    `json:"ip_address"`
	UserAgent   string    `json:"user_agent"`
	IsExpired   bool      `json:"is_expired"`
}

// NewSessionReaper creates a new session reaper instance
func NewSessionReaper(redisClient *redis.Client, config *ReaperConfig) *SessionReaper {
	if config == nil {
		config = DefaultReaperConfig()
	}
	
	return &SessionReaper{
		redisClient: redisClient,
		config:      config,
	}
}

// Start begins the session reaper background process
func (r *SessionReaper) Start(ctx context.Context) {
	if r.config.EnableLogging {
		slog.Info("Starting session reaper",
			"cleanup_interval", r.config.CleanupInterval,
			"session_ttl", r.config.SessionTTL,
			"inactivity_timeout", r.config.InactivityTimeout)
	}
	
	ticker := time.NewTicker(r.config.CleanupInterval)
	defer ticker.Stop()
	
	for {
		select {
		case <-ctx.Done():
			if r.config.EnableLogging {
				slog.Info("Session reaper stopped")
			}
			return
		case <-ticker.C:
			r.cleanupExpiredSessions(ctx)
			r.cleanupDeadSessions(ctx)
			r.cleanupOrphanedResources(ctx)
		}
	}
}

// cleanupExpiredSessions removes sessions that have exceeded their TTL
func (r *SessionReaper) cleanupExpiredSessions(ctx context.Context) {
	if r.config.EnableLogging {
		slog.Info("Cleaning up expired sessions")
	}
	
	// Find all session keys
	pattern := "session:*"
	keys, err := r.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		slog.Error("Failed to get session keys", "error", err)
		return
	}
	
	expiredCount := 0
	processedCount := 0
	
	for _, key := range keys {
		// Respect batch size limit
		if processedCount >= r.config.BatchSize {
			break
		}
		processedCount++
		
		// Get session TTL
		ttl, err := r.redisClient.TTL(ctx, key).Result()
		if err != nil {
			continue
		}
		
		// Check if session has expired
		if ttl <= 0 {
			// Get session info before deleting for logging
			sessionData, err := r.redisClient.Get(ctx, key).Result()
			if err == nil && r.config.EnableLogging {
				var session SessionInfo
				if err := json.Unmarshal([]byte(sessionData), &session); err == nil {
					slog.Info("Removing expired session",
						"session_id", session.SessionID,
						"player_id", session.PlayerID,
						"created_at", session.CreatedAt)
				}
			}
			
			// Delete expired session
			if err := r.redisClient.Del(ctx, key).Err(); err != nil {
				slog.Error("Failed to delete expired session", "key", key, "error", err)
			} else {
				expiredCount++
				// Also clean up associated player online status
				r.clearPlayerOnlineStatus(ctx, key)
			}
		}
	}
	
	if r.config.EnableLogging && expiredCount > 0 {
		slog.Info("Expired sessions cleanup completed",
			"expired_count", expiredCount,
			"processed_count", processedCount)
	}
}

// cleanupDeadSessions removes sessions that are inactive for too long
func (r *SessionReaper) cleanupDeadSessions(ctx context.Context) {
	if r.config.EnableLogging {
		slog.Info("Cleaning up dead sessions (inactivity timeout)")
	}
	
	// Find all online players
	pattern := "user:*:online"
	keys, err := r.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		slog.Error("Failed to get online player keys", "error", err)
		return
	}
	
	deadCount := 0
	notifiedCount := 0
	cutoffTime := time.Now().Add(-r.config.InactivityTimeout)
	
	for _, key := range keys {
		// Get last active timestamp
		lastActiveStr, err := r.redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		
		var lastActive time.Time
		if err := json.Unmarshal([]byte(lastActiveStr), &lastActive); err != nil {
			// If not JSON, try parsing as timestamp
			if timestamp, err := time.Parse(time.RFC3339, lastActiveStr); err == nil {
				lastActive = timestamp
			} else {
				continue
			}
		}
		
		// Check if session is dead (inactive too long)
		if lastActive.Before(cutoffTime) {
			// Extract player ID from key
			playerID := extractPlayerIDFromKey(key)
			
			// Notify player before cleanup if configured
			if r.config.NotifyBeforeCleanup {
				r.notifyPlayer(ctx, playerID, r.config.NotificationMessage)
				notifiedCount++
				
				// Give a short grace period after notification
				time.Sleep(2 * time.Second)
			}
			
			// Kill the dead session
			if err := r.killSession(ctx, playerID); err != nil {
				slog.Error("Failed to kill dead session", "player_id", playerID, "error", err)
			} else {
				deadCount++
				if r.config.EnableLogging {
					slog.Info("Killed dead session due to inactivity",
						"player_id", playerID,
						"last_active", lastActive,
						"inactivity_duration", time.Since(lastActive))
				}
			}
		}
	}
	
	if r.config.EnableLogging && deadCount > 0 {
		slog.Info("Dead sessions cleanup completed",
			"dead_count", deadCount,
			"notified_count", notifiedCount)
	}
}

// cleanupOrphanedResources removes resources that are no longer associated with active sessions
func (r *SessionReaper) cleanupOrphanedResources(ctx context.Context) {
	if r.config.EnableLogging {
		slog.Info("Cleaning up orphaned resources")
	}
	
	// Get all active sessions
	activeSessions := r.getActiveSessions(ctx)
	
	// Clean up orphaned player locks
	r.cleanupOrphanedLocks(ctx, activeSessions)
	
	// Clean up orphaned matchmaking queues
	r.cleanupOrphanedQueues(ctx, activeSessions)
	
	// Clean up orphaned party invites
	r.cleanupOrphanedInvites(ctx, activeSessions)
	
	// Clean up orphaned temporary data
	r.cleanupOrphanedTempData(ctx, activeSessions)
}

// killSession forcibly terminates a player's session
func (r *SessionReaper) killSession(ctx context.Context, playerID string) error {
	// Remove online status
	if err := r.redisClient.Del(ctx, "user:"+playerID+":online").Err(); err != nil {
		return err
	}
	
	// Find and delete session key
	pattern := "session:*"
	keys, err := r.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return err
	}
	
	for _, key := range keys {
		sessionData, err := r.redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		
		var session SessionInfo
		if err := json.Unmarshal([]byte(sessionData), &session); err == nil {
			if session.PlayerID == playerID {
				r.redisClient.Del(ctx, key)
				break
			}
		}
	}
	
	// Publish session kill event
	killEvent := map[string]interface{}{
		"type":      "session_killed",
		"player_id": playerID,
		"reason":    "inactivity_timeout",
		"timestamp": time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(killEvent)
	r.redisClient.Publish(ctx, "session:killed", eventJSON)
	
	return nil
}

// notifyPlayer sends a notification to a player before session cleanup
func (r *SessionReaper) notifyPlayer(ctx context.Context, playerID string, message string) {
	notification := map[string]interface{}{
		"type":      "session_warning",
		"message":   message,
		"player_id": playerID,
		"timestamp": time.Now().Unix(),
		"timeout":   r.config.InactivityTimeout.Seconds(),
	}
	
	notificationJSON, _ := json.Marshal(notification)
	
	// Publish to player's notification channel
	r.redisClient.Publish(ctx, "notification:"+playerID, notificationJSON)
	
	// Also store for offline players (they'll see it when they reconnect)
	offlineKey := "notifications:offline:" + playerID
	r.redisClient.LPush(ctx, offlineKey, notificationJSON)
	r.redisClient.Expire(ctx, offlineKey, 24*time.Hour)
}

// getActiveSessions returns a map of all active session IDs
func (r *SessionReaper) getActiveSessions(ctx context.Context) map[string]bool {
	activeSessions := make(map[string]bool)
	
	pattern := "session:*"
	keys, err := r.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return activeSessions
	}
	
	for _, key := range keys {
		activeSessions[key] = true
	}
	
	return activeSessions
}

// cleanupOrphanedLocks removes lock keys without associated sessions
func (r *SessionReaper) cleanupOrphanedLocks(ctx context.Context, activeSessions map[string]bool) {
	pattern := "lock:*"
	keys, err := r.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return
	}
	
	cleaned := 0
	for _, key := range keys {
		// Check if this lock is associated with an active session
		// Locks usually have format: lock:session_id:resource
		isOrphaned := true
		
		for sessionKey := range activeSessions {
			if contains(key, sessionKey) {
				isOrphaned = false
				break
			}
		}
		
		if isOrphaned {
			// Check lock age - don't delete fresh locks
			lockAge, err := r.redisClient.TTL(ctx, key).Result()
			if err == nil && lockAge < 5*time.Minute {
				continue // Lock is relatively new, keep it
			}
			
			if err := r.redisClient.Del(ctx, key).Err(); err == nil {
				cleaned++
			}
		}
	}
	
	if r.config.EnableLogging && cleaned > 0 {
		slog.Info("Cleaned up orphaned locks", "count", cleaned)
	}
}

// cleanupOrphanedQueues removes matchmaking queue entries without active sessions
func (r *SessionReaper) cleanupOrphanedQueues(ctx context.Context, activeSessions map[string]bool) {
	// Find all matchmaking queues
	queuePattern := "queue:*"
	queues, err := r.redisClient.Keys(ctx, queuePattern).Result()
	if err != nil {
		return
	}
	
	totalCleaned := 0
	
	for _, queue := range queues {
		// Get all players in this queue
		players, err := r.redisClient.SMembers(ctx, queue).Result()
		if err != nil {
			continue
		}
		
		cleaned := 0
		for _, playerID := range players {
			// Check if player has an active session
			_, err := r.redisClient.Get(ctx, "user:"+playerID+":online").Result()
			if err != nil {
				// Remove orphaned player from queue
				r.redisClient.SRem(ctx, queue, playerID)
				cleaned++
			}
		}
		
		totalCleaned += cleaned
		
		// If queue is empty, remove it
		size, _ := r.redisClient.SCard(ctx, queue).Result()
		if size == 0 {
			r.redisClient.Del(ctx, queue)
		}
	}
	
	if r.config.EnableLogging && totalCleaned > 0 {
		slog.Info("Cleaned up orphaned queue entries", "count", totalCleaned)
	}
}

// cleanupOrphanedInvites removes expired or orphaned party/guild invites
func (r *SessionReaper) cleanupOrphanedInvites(ctx context.Context, activeSessions map[string]bool) {
	// Find all invite keys
	invitePattern := "invite:*"
	keys, err := r.redisClient.Keys(ctx, invitePattern).Result()
	if err != nil {
		return
	}
	
	cleaned := 0
	now := time.Now().Unix()
	
	for _, key := range keys {
		// Get invite data
		inviteData, err := r.redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		
		var invite struct {
			FromPlayer string `json:"from_player"`
			ToPlayer   string `json:"to_player"`
			ExpiresAt  int64  `json:"expires_at"`
		}
		
		if err := json.Unmarshal([]byte(inviteData), &invite); err != nil {
			continue
		}
		
		// Check if invite has expired
		if invite.ExpiresAt < now {
			r.redisClient.Del(ctx, key)
			cleaned++
			continue
		}
		
		// Check if either player still has active session
		_, fromActive := activeSessions["session:"+invite.FromPlayer]
		_, toActive := activeSessions["session:"+invite.ToPlayer]
		
		if !fromActive || !toActive {
			r.redisClient.Del(ctx, key)
			cleaned++
		}
	}
	
	if r.config.EnableLogging && cleaned > 0 {
		slog.Info("Cleaned up orphaned invites", "count", cleaned)
	}
}

// cleanupOrphanedTempData removes temporary data without associated sessions
func (r *SessionReaper) cleanupOrphanedTempData(ctx context.Context, activeSessions map[string]bool) {
	// Patterns for temporary data
	tempPatterns := []string{
		"temp:*",
		"cache:*",
		"pending:*",
	}
	
	totalCleaned := 0
	
	for _, pattern := range tempPatterns {
		keys, err := r.redisClient.Keys(ctx, pattern).Result()
		if err != nil {
			continue
		}
		
		for _, key := range keys {
			// Check if this temp data is associated with a session
			isAssociated := false
			
			for sessionKey := range activeSessions {
				if contains(key, sessionKey) {
					isAssociated = true
					break
				}
			}
			
			if !isAssociated {
				// Check age of temp data
				ttl, err := r.redisClient.TTL(ctx, key).Result()
				if err == nil && ttl > 1*time.Hour {
					// Data is old and orphaned, delete it
					if err := r.redisClient.Del(ctx, key).Err(); err == nil {
						totalCleaned++
					}
				}
			}
		}
	}
	
	if r.config.EnableLogging && totalCleaned > 0 {
		slog.Info("Cleaned up orphaned temporary data", "count", totalCleaned)
	}
}

// clearPlayerOnlineStatus removes online status and related data for a player
func (r *SessionReaper) clearPlayerOnlineStatus(ctx context.Context, sessionKey string) {
	// Extract player ID from session key
	playerID := extractPlayerIDFromSessionKey(sessionKey)
	if playerID == "" {
		return
	}
	
	// Clear online status
	r.redisClient.Del(ctx, "user:"+playerID+":online")
	
	// Clear presence data
	r.redisClient.Del(ctx, "presence:"+playerID)
	
	// Clear current zone/room
	r.redisClient.Del(ctx, "player:zone:"+playerID)
	
	// Publish player offline event
	offlineEvent := map[string]interface{}{
		"type":      "player_offline",
		"player_id": playerID,
		"timestamp": time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(offlineEvent)
	r.redisClient.Publish(ctx, "player:offline", eventJSON)
}

// GetSessionStats returns statistics about current sessions
func (r *SessionReaper) GetSessionStats(ctx context.Context) map[string]interface{} {
	// Count active sessions
	sessionPattern := "session:*"
	sessionKeys, err := r.redisClient.Keys(ctx, sessionPattern).Result()
	activeSessions := len(sessionKeys)
	
	// Count online players
	onlinePattern := "user:*:online"
	onlineKeys, err := r.redisClient.Keys(ctx, onlinePattern).Result()
	onlinePlayers := len(onlineKeys)
	
	// Count orphaned resources
	orphanedResources := r.countOrphanedResources(ctx)
	
	stats := map[string]interface{}{
		"active_sessions":    activeSessions,
		"online_players":     onlinePlayers,
		"orphaned_resources": orphanedResources,
		"cleanup_interval":   r.config.CleanupInterval.String(),
		"session_ttl":        r.config.SessionTTL.String(),
		"inactivity_timeout": r.config.InactivityTimeout.String(),
		"last_cleanup":       time.Now().Unix(),
	}
	
	return stats
}

// countOrphanedResources counts orphaned resources for statistics
func (r *SessionReaper) countOrphanedResources(ctx context.Context) int {
	count := 0
	
	// Count orphaned locks
	lockPattern := "lock:*"
	lockKeys, _ := r.redisClient.Keys(ctx, lockPattern).Result()
	count += len(lockKeys)
	
	// Count orphaned invites
	invitePattern := "invite:*"
	inviteKeys, _ := r.redisClient.Keys(ctx, invitePattern).Result()
	count += len(inviteKeys)
	
	return count
}

// ForceCleanup triggers an immediate cleanup cycle
func (r *SessionReaper) ForceCleanup(ctx context.Context) {
	if r.config.EnableLogging {
		slog.Info("Forcing immediate cleanup cycle")
	}
	
	r.cleanupExpiredSessions(ctx)
	r.cleanupDeadSessions(ctx)
	r.cleanupOrphanedResources(ctx)
}

// UpdateConfig updates the reaper configuration dynamically
func (r *SessionReaper) UpdateConfig(config *ReaperConfig) {
	r.config = config
	if r.config.EnableLogging {
		slog.Info("Session reaper configuration updated",
			"cleanup_interval", r.config.CleanupInterval,
			"session_ttl", r.config.SessionTTL,
			"inactivity_timeout", r.config.InactivityTimeout)
	}
}

// ========== HELPER FUNCTIONS ==========

// extractPlayerIDFromKey extracts player ID from Redis key
func extractPlayerIDFromKey(key string) string {
	// Key format: user:PLAYER_ID:online
	parts := splitString(key, ":")
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

// extractPlayerIDFromSessionKey extracts player ID from session key
func extractPlayerIDFromSessionKey(key string) string {
	// Key format: session:PLAYER_ID_TIMESTAMP
	parts := splitString(key, ":")
	if len(parts) >= 2 {
		// Session ID format: PLAYER_ID_TIMESTAMP
		sessionParts := splitString(parts[1], "_")
		if len(sessionParts) >= 1 {
			return sessionParts[0]
		}
		return parts[1]
	}
	return ""
}

// contains checks if a string contains a substring
func contains(str, substr string) bool {
	return len(str) >= len(substr) && (str == substr || len(substr) == 0 || 
		(len(str) > 0 && len(substr) > 0 && 
		(str[0:min(len(str), len(substr))] == substr || 
		 indexOfSubstring(str, substr) >= 0)))
}

// indexOfSubstring finds the index of a substring
func indexOfSubstring(str, substr string) int {
	for i := 0; i <= len(str)-len(substr); i++ {
		if str[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

// splitString splits a string by a separator
func splitString(s, sep string) []string {
	var result []string
	start := 0
	for i := 0; i <= len(s)-len(sep); i++ {
		if s[i:i+len(sep)] == sep {
			result = append(result, s[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	result = append(result, s[start:])
	return result
}

// min returns the minimum of two integers
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// RunReaperStandalone runs the reaper as a standalone service
func RunReaperStandalone(redisClient *redis.Client) {
	config := DefaultReaperConfig()
	reaper := NewSessionReaper(redisClient, config)
	
	ctx := context.Background()
	
	slog.Info("Starting session reaper in standalone mode")
	
	// Start the reaper
	go reaper.Start(ctx)
	
	// Also start a goroutine to report stats periodically
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				stats := reaper.GetSessionStats(ctx)
				slog.Info("Session reaper statistics", "stats", stats)
			}
		}
	}()
	
	// Block forever
	select {}
}