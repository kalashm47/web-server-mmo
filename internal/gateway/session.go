// internal/gateway/session.go
package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// SessionManager handles session management for the gateway
type SessionManager struct {
	redisClient *redis.Client
	config      *SessionConfig
	sessions    sync.Map // In-memory cache for active sessions
}

// SessionConfig holds configuration for session management
type SessionConfig struct {
	SessionTTL         time.Duration // How long a session lasts
	IdleTimeout        time.Duration // How long before idle session expires
	MaxSessionsPerUser int           // Maximum concurrent sessions per user
	EnableRedis        bool          // Whether to use Redis for session storage
	EnableMemoryCache  bool          // Whether to use in-memory cache
	MemoryCacheTTL     time.Duration // How long to keep sessions in memory cache
}

// Session represents a user session
type Session struct {
	ID           string                 `json:"id"`
	UserID       string                 `json:"user_id"`
	Username     string                 `json:"username"`
	Email        string                 `json:"email"`
	Role         string                 `json:"role"`
	Token        string                 `json:"token"`
	RefreshToken string                 `json:"refresh_token"`
	CreatedAt    time.Time              `json:"created_at"`
	ExpiresAt    time.Time              `json:"expires_at"`
	LastActive   time.Time              `json:"last_active"`
	IPAddress    string                 `json:"ip_address"`
	UserAgent    string                 `json:"user_agent"`
	DeviceID     string                 `json:"device_id"`
	Location     string                 `json:"location"`
	Metadata     map[string]interface{} `json:"metadata"`
	IsValid      bool                   `json:"is_valid"`
}

// SessionInfo contains basic session information (for quick access)
type SessionInfo struct {
	SessionID  string    `json:"session_id"`
	UserID     string    `json:"user_id"`
	Username   string    `json:"username"`
	ExpiresAt  time.Time `json:"expires_at"`
	LastActive time.Time `json:"last_active"`
}

// SessionStats contains statistics about active sessions
type SessionStats struct {
	TotalSessions   int            `json:"total_sessions"`
	ActiveSessions  int            `json:"active_sessions"`
	SessionsPerUser map[string]int `json:"sessions_per_user"`
	TotalUsers      int            `json:"total_users"`
}

// DefaultSessionConfig returns a default session configuration
func DefaultSessionConfig() *SessionConfig {
	return &SessionConfig{
		SessionTTL:         24 * time.Hour,
		IdleTimeout:        30 * time.Minute,
		MaxSessionsPerUser: 5,
		EnableRedis:        true,
		EnableMemoryCache:  true,
		MemoryCacheTTL:     5 * time.Minute,
	}
}

// NewSessionManager creates a new session manager
func NewSessionManager(redisClient *redis.Client, config *SessionConfig) *SessionManager {
	if config == nil {
		config = DefaultSessionConfig()
	}
	
	return &SessionManager{
		redisClient: redisClient,
		config:      config,
		sessions:    sync.Map{},
	}
}

// CreateSession creates a new session for a user
func (sm *SessionManager) CreateSession(ctx context.Context, userID, username, email, role, ipAddress, userAgent string, metadata map[string]interface{}) (*Session, error) {
	// Check if user has exceeded max sessions
	if err := sm.checkMaxSessions(ctx, userID); err != nil {
		return nil, err
	}
	
	// Generate session ID and tokens
	sessionID := generateSessionID()
	token := generateToken()
	refreshToken := generateToken()
	
	now := time.Now()
	
	session := &Session{
		ID:           sessionID,
		UserID:       userID,
		Username:     username,
		Email:        email,
		Role:         role,
		Token:        token,
		RefreshToken: refreshToken,
		CreatedAt:    now,
		ExpiresAt:    now.Add(sm.config.SessionTTL),
		LastActive:   now,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		DeviceID:     generateDeviceID(ipAddress, userAgent),
		Metadata:     metadata,
		IsValid:      true,
	}
	
	// Store session
	if err := sm.storeSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to store session: %w", err)
	}
	
	// Cache in memory
	if sm.config.EnableMemoryCache {
		sm.sessions.Store(sessionID, session)
	}
	
	// Add to user's session list
	sm.addUserSession(ctx, userID, sessionID)
	
	return session, nil
}

// GetSession retrieves a session by ID
func (sm *SessionManager) GetSession(ctx context.Context, sessionID string) (*Session, error) {
	// Check memory cache first
	if sm.config.EnableMemoryCache {
		if cached, ok := sm.sessions.Load(sessionID); ok {
			session := cached.(*Session)
			if session.IsValid && session.ExpiresAt.After(time.Now()) {
				return session, nil
			}
			// Invalid session in cache, remove it
			sm.sessions.Delete(sessionID)
		}
	}
	
	// Check Redis
	if sm.config.EnableRedis {
		sessionKey := fmt.Sprintf("session:%s", sessionID)
		sessionData, err := sm.redisClient.Get(ctx, sessionKey).Result()
		if err != nil {
			if err == redis.Nil {
				return nil, fmt.Errorf("session not found")
			}
			return nil, fmt.Errorf("failed to get session: %w", err)
		}
		
		var session Session
		if err := json.Unmarshal([]byte(sessionData), &session); err != nil {
			return nil, fmt.Errorf("failed to unmarshal session: %w", err)
		}
		
		// Check if session is expired
		if session.ExpiresAt.Before(time.Now()) {
			sm.DeleteSession(ctx, sessionID)
			return nil, fmt.Errorf("session expired")
		}
		
		// Check if session is valid
		if !session.IsValid {
			return nil, fmt.Errorf("session invalid")
		}
		
		// Cache in memory
		if sm.config.EnableMemoryCache {
			sm.sessions.Store(sessionID, &session)
		}
		
		return &session, nil
	}
	
	return nil, fmt.Errorf("no session storage available")
}

// GetSessionByToken retrieves a session using the access token
func (sm *SessionManager) GetSessionByToken(ctx context.Context, token string) (*Session, error) {
	// Try to get session ID from token mapping
	tokenKey := fmt.Sprintf("token:%s", token)
	sessionID, err := sm.redisClient.Get(ctx, tokenKey).Result()
	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}
	
	return sm.GetSession(ctx, sessionID)
}

// UpdateSession updates an existing session
func (sm *SessionManager) UpdateSession(ctx context.Context, session *Session) error {
	// Update last active timestamp
	session.LastActive = time.Now()
	
	// Store updated session
	if err := sm.storeSession(ctx, session); err != nil {
		return fmt.Errorf("failed to update session: %w", err)
	}
	
	// Update memory cache
	if sm.config.EnableMemoryCache {
		sm.sessions.Store(session.ID, session)
	}
	
	return nil
}

// RefreshSession refreshes a session (extends expiration)
func (sm *SessionManager) RefreshSession(ctx context.Context, sessionID string) (*Session, error) {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	
	// Extend expiration
	session.ExpiresAt = time.Now().Add(sm.config.SessionTTL)
	session.LastActive = time.Now()
	
	if err := sm.storeSession(ctx, session); err != nil {
		return nil, err
	}
	
	return session, nil
}

// DeleteSession deletes a session
func (sm *SessionManager) DeleteSession(ctx context.Context, sessionID string) error {
	// Get session before deleting to get user ID
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		// Session might already be gone, try to delete directly
		sm.deleteSessionData(ctx, sessionID, "")
		return nil
	}
	
	// Delete session data
	return sm.deleteSessionData(ctx, sessionID, session.UserID)
}

// DeleteAllUserSessions deletes all sessions for a user
func (sm *SessionManager) DeleteAllUserSessions(ctx context.Context, userID string) error {
	// Get all session IDs for user
	userKey := fmt.Sprintf("user:sessions:%s", userID)
	sessionIDs, err := sm.redisClient.SMembers(ctx, userKey).Result()
	if err != nil {
		return fmt.Errorf("failed to get user sessions: %w", err)
	}
	
	// Delete each session
	for _, sessionID := range sessionIDs {
		sm.deleteSessionData(ctx, sessionID, userID)
	}
	
	return nil
}

// ValidateSession checks if a session is valid and updates last active
func (sm *SessionManager) ValidateSession(ctx context.Context, sessionID string) (bool, error) {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return false, err
	}
	
	// Check if session is expired
	if session.ExpiresAt.Before(time.Now()) {
		sm.DeleteSession(ctx, sessionID)
		return false, fmt.Errorf("session expired")
	}
	
	// Check idle timeout
	if time.Since(session.LastActive) > sm.config.IdleTimeout {
		sm.DeleteSession(ctx, sessionID)
		return false, fmt.Errorf("session idle timeout")
	}
	
	// Update last active
	session.LastActive = time.Now()
	sm.UpdateSession(ctx, session)
	
	return true, nil
}

// GetSessionStats returns statistics about active sessions
func (sm *SessionManager) GetSessionStats(ctx context.Context) (*SessionStats, error) {
	stats := &SessionStats{
		SessionsPerUser: make(map[string]int),
	}
	
	if sm.config.EnableRedis {
		// Get all session keys
		keys, err := sm.redisClient.Keys(ctx, "session:*").Result()
		if err != nil {
			return nil, err
		}
		
		stats.TotalSessions = len(keys)
		
		// Count active sessions and group by user
		for _, key := range keys {
			sessionData, err := sm.redisClient.Get(ctx, key).Result()
			if err != nil {
				continue
			}
			
			var session Session
			if err := json.Unmarshal([]byte(sessionData), &session); err != nil {
				continue
			}
			
			if session.IsValid && session.ExpiresAt.After(time.Now()) {
				stats.ActiveSessions++
				stats.SessionsPerUser[session.UserID]++
			}
		}
		
		stats.TotalUsers = len(stats.SessionsPerUser)
	}
	
	return stats, nil
}

// GetUserSessions returns all sessions for a specific user
func (sm *SessionManager) GetUserSessions(ctx context.Context, userID string) ([]*Session, error) {
	sessions := []*Session{}
	
	userKey := fmt.Sprintf("user:sessions:%s", userID)
	sessionIDs, err := sm.redisClient.SMembers(ctx, userKey).Result()
	if err != nil {
		return nil, err
	}
	
	for _, sessionID := range sessionIDs {
		session, err := sm.GetSession(ctx, sessionID)
		if err == nil {
			sessions = append(sessions, session)
		}
	}
	
	return sessions, nil
}

// RevokeSession revokes a session (marks as invalid)
func (sm *SessionManager) RevokeSession(ctx context.Context, sessionID string) error {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	
	session.IsValid = false
	
	return sm.storeSession(ctx, session)
}

// CleanupExpiredSessions removes expired sessions
func (sm *SessionManager) CleanupExpiredSessions(ctx context.Context) error {
	if !sm.config.EnableRedis {
		return nil
	}
	
	// Get all session keys
	keys, err := sm.redisClient.Keys(ctx, "session:*").Result()
	if err != nil {
		return err
	}
	
	cleaned := 0
	for _, key := range keys {
		sessionData, err := sm.redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		
		var session Session
		if err := json.Unmarshal([]byte(sessionData), &session); err != nil {
			continue
		}
		
		// Check if session is expired
		if session.ExpiresAt.Before(time.Now()) || !session.IsValid {
			// Extract session ID from key
			sessionID := key[8:] // Remove "session:" prefix
			sm.deleteSessionData(ctx, sessionID, session.UserID)
			cleaned++
		}
	}
	
	if cleaned > 0 {
		fmt.Printf("Cleaned up %d expired sessions\n", cleaned)
	}
	
	return nil
}

// StartCleanupScheduler starts a background goroutine to clean up expired sessions
func (sm *SessionManager) StartCleanupScheduler(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sm.CleanupExpiredSessions(ctx)
		}
	}
}

// ========== PRIVATE HELPER METHODS ==========

// storeSession stores a session in Redis and memory
func (sm *SessionManager) storeSession(ctx context.Context, session *Session) error {
	if !sm.config.EnableRedis {
		return nil
	}
	
	sessionKey := fmt.Sprintf("session:%s", session.ID)
	sessionData, err := json.Marshal(session)
	if err != nil {
		return err
	}
	
	// Store session with TTL
	ttl := time.Until(session.ExpiresAt)
	if err := sm.redisClient.Set(ctx, sessionKey, sessionData, ttl).Err(); err != nil {
		return err
	}
	
	// Store token to session mapping
	tokenKey := fmt.Sprintf("token:%s", session.Token)
	if err := sm.redisClient.Set(ctx, tokenKey, session.ID, ttl).Err(); err != nil {
		return err
	}
	
	// Store refresh token mapping
	refreshKey := fmt.Sprintf("refresh:%s", session.RefreshToken)
	if err := sm.redisClient.Set(ctx, refreshKey, session.ID, ttl*2).Err(); err != nil {
		return err
	}
	
	return nil
}

// deleteSessionData deletes all session-related data
func (sm *SessionManager) deleteSessionData(ctx context.Context, sessionID, userID string) error {
	// Get session to retrieve token if userID not provided
	if userID == "" {
		session, err := sm.GetSession(ctx, sessionID)
		if err == nil {
			userID = session.UserID
			// Delete token mappings
			sm.redisClient.Del(ctx, fmt.Sprintf("token:%s", session.Token))
			sm.redisClient.Del(ctx, fmt.Sprintf("refresh:%s", session.RefreshToken))
		}
	}
	
	// Delete session
	sessionKey := fmt.Sprintf("session:%s", sessionID)
	if err := sm.redisClient.Del(ctx, sessionKey).Err(); err != nil {
		return err
	}
	
	// Remove from user's session list
	if userID != "" {
		userKey := fmt.Sprintf("user:sessions:%s", userID)
		sm.redisClient.SRem(ctx, userKey, sessionID)
	}
	
	// Remove from memory cache
	sm.sessions.Delete(sessionID)
	
	return nil
}

// addUserSession adds a session ID to the user's session set
func (sm *SessionManager) addUserSession(ctx context.Context, userID, sessionID string) error {
	userKey := fmt.Sprintf("user:sessions:%s", userID)
	return sm.redisClient.SAdd(ctx, userKey, sessionID).Err()
}

// checkMaxSessions checks if user has exceeded maximum allowed sessions
func (sm *SessionManager) checkMaxSessions(ctx context.Context, userID string) error {
	if sm.config.MaxSessionsPerUser <= 0 {
		return nil
	}
	
	userKey := fmt.Sprintf("user:sessions:%s", userID)
	count, err := sm.redisClient.SCard(ctx, userKey).Result()
	if err != nil {
		return err
	}
	
	if int(count) >= sm.config.MaxSessionsPerUser {
		// Get oldest session and remove it
		sessionIDs, err := sm.redisClient.SMembers(ctx, userKey).Result()
		if err == nil && len(sessionIDs) > 0 {
			// Find and delete the oldest session
			var oldestSession *Session
			for _, sessionID := range sessionIDs {
				session, err := sm.GetSession(ctx, sessionID)
				if err == nil {
					if oldestSession == nil || session.CreatedAt.Before(oldestSession.CreatedAt) {
						oldestSession = session
					}
				}
			}
			
			if oldestSession != nil {
				sm.DeleteSession(ctx, oldestSession.ID)
			}
		}
	}
	
	return nil
}

// ========== SESSION INFO METHODS ==========

// GetSessionInfo returns basic session information (faster than full session)
func (sm *SessionManager) GetSessionInfo(ctx context.Context, sessionID string) (*SessionInfo, error) {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	
	return &SessionInfo{
		SessionID:  session.ID,
		UserID:     session.UserID,
		Username:   session.Username,
		ExpiresAt:  session.ExpiresAt,
		LastActive: session.LastActive,
	}, nil
}

// IsSessionActive checks if a session is currently active
func (sm *SessionManager) IsSessionActive(ctx context.Context, sessionID string) bool {
	valid, err := sm.ValidateSession(ctx, sessionID)
	return err == nil && valid
}

// GetActiveSessionCount returns the number of active sessions
func (sm *SessionManager) GetActiveSessionCount(ctx context.Context) (int, error) {
	stats, err := sm.GetSessionStats(ctx)
	if err != nil {
		return 0, err
	}
	return stats.ActiveSessions, nil
}

// ========== SESSION METADATA METHODS ==========

// UpdateSessionMetadata updates metadata for a session
func (sm *SessionManager) UpdateSessionMetadata(ctx context.Context, sessionID string, metadata map[string]interface{}) error {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	
	if session.Metadata == nil {
		session.Metadata = make(map[string]interface{})
	}
	
	for key, value := range metadata {
		session.Metadata[key] = value
	}
	
	return sm.UpdateSession(ctx, session)
}

// GetSessionMetadata retrieves session metadata
func (sm *SessionManager) GetSessionMetadata(ctx context.Context, sessionID string) (map[string]interface{}, error) {
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	
	return session.Metadata, nil
}

// ========== TOKEN MANAGEMENT ==========

// RefreshAccessToken generates a new access token using the refresh token
func (sm *SessionManager) RefreshAccessToken(ctx context.Context, refreshToken string) (string, error) {
	// Get session ID from refresh token
	refreshKey := fmt.Sprintf("refresh:%s", refreshToken)
	sessionID, err := sm.redisClient.Get(ctx, refreshKey).Result()
	if err != nil {
		return "", fmt.Errorf("invalid refresh token")
	}
	
	// Get session
	session, err := sm.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	
	// Generate new token
	newToken := generateToken()
	
	// Update session with new token
	oldToken := session.Token
	session.Token = newToken
	
	if err := sm.storeSession(ctx, session); err != nil {
		return "", err
	}
	
	// Remove old token mapping
	sm.redisClient.Del(ctx, fmt.Sprintf("token:%s", oldToken))
	
	return newToken, nil
}

// ========== GENERATOR FUNCTIONS ==========

// generateSessionID generates a unique session ID
func generateSessionID() string {
	bytes := make([]byte, 32)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// generateToken generates a random token
func generateToken() string {
	bytes := make([]byte, 64)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// generateDeviceID generates a device ID based on IP and user agent
func generateDeviceID(ipAddress, userAgent string) string {
	data := fmt.Sprintf("%s:%s:%d", ipAddress, userAgent, time.Now().UnixNano()/1e6)
	// In production, hash this data
	return fmt.Sprintf("device_%x", len(data))
}

// ========== VALIDATION FUNCTIONS ==========

// ValidateSessionToken validates that a session token is valid for a user
func (sm *SessionManager) ValidateSessionToken(ctx context.Context, userID, token string) (bool, error) {
	session, err := sm.GetSessionByToken(ctx, token)
	if err != nil {
		return false, err
	}
	
	return session.UserID == userID && session.IsValid && session.ExpiresAt.After(time.Now()), nil
}

// GetUserIDFromToken returns the user ID associated with a token
func (sm *SessionManager) GetUserIDFromToken(ctx context.Context, token string) (string, error) {
	session, err := sm.GetSessionByToken(ctx, token)
	if err != nil {
		return "", err
	}
	
	return session.UserID, nil
}