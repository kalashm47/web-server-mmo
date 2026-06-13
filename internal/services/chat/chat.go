// internal/services/chat/chat.go
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ChatChannel represents a chat channel (global, guild, party, private)
type ChatChannel struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Type        string                 `json:"type"` // global, guild, party, private, system
	CreatedAt   time.Time              `json:"created_at"`
	MemberCount int                    `json:"member_count"`
	Metadata    map[string]interface{} `json:"metadata"`
}

// ChatMessage represents a message in the chat system
type ChatMessage struct {
	ID        string                 `json:"id"`
	ChannelID string                 `json:"channel_id"`
	Channel   string                 `json:"channel"`
	UserID    string                 `json:"user_id"`
	Username  string                 `json:"username"`
	Message   string                 `json:"message"`
	Timestamp int64                  `json:"timestamp"`
	Type      string                 `json:"type"` // normal, system, announcement, whisper
	Mentions  []string               `json:"mentions,omitempty"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// ChatUser represents a user in the chat system
type ChatUser struct {
	UserID      string    `json:"user_id"`
	Username    string    `json:"username"`
	Channel     string    `json:"channel"`
	JoinedAt    time.Time `json:"joined_at"`
	LastActive  time.Time `json:"last_active"`
	IsMuted     bool      `json:"is_muted"`
	MutedUntil  time.Time `json:"muted_until,omitempty"`
}

// ChatService manages the chat system
type ChatService struct {
	redisClient *redis.Client
	channels    map[string]*ChatChannel
	users       map[string]*ChatUser
	messageHistory map[string][]*ChatMessage
	mu          sync.RWMutex
	config      *ChatConfig
}

// ChatConfig holds configuration for the chat service
type ChatConfig struct {
	MaxMessageLength    int           // Maximum characters per message
	MessageHistoryLimit int           // Number of messages to keep per channel
	CooldownSeconds     int           // Seconds between messages per user
	EnableProfanityFilter bool        // Enable profanity filtering
	EnableMentions      bool          // Enable user mentions
	EnableEmojis        bool          // Enable emoji support
	GlobalChannel       string        // Name of the global channel
	SystemChannel       string        // Name of the system channel
}

// DefaultChatConfig returns default chat configuration
func DefaultChatConfig() *ChatConfig {
	return &ChatConfig{
		MaxMessageLength:    500,
		MessageHistoryLimit: 100,
		CooldownSeconds:     2,
		EnableProfanityFilter: true,
		EnableMentions:      true,
		EnableEmojis:        true,
		GlobalChannel:       "global",
		SystemChannel:       "system",
	}
}

// NewChatService creates a new chat service instance
func NewChatService(redisClient *redis.Client, config *ChatConfig) *ChatService {
	if config == nil {
		config = DefaultChatConfig()
	}
	
	service := &ChatService{
		redisClient:    redisClient,
		channels:       make(map[string]*ChatChannel),
		users:          make(map[string]*ChatUser),
		messageHistory: make(map[string][]*ChatMessage),
		config:         config,
	}
	
	// Initialize default channels
	service.initDefaultChannels()
	
	// Start cleanup goroutine
	go service.cleanupInactiveUsers()
	
	return service
}

// initDefaultChannels initializes default chat channels
func (cs *ChatService) initDefaultChannels() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	// Global channel
	cs.channels[cs.config.GlobalChannel] = &ChatChannel{
		ID:        generateChannelID(),
		Name:      cs.config.GlobalChannel,
		Type:      "global",
		CreatedAt: time.Now(),
		Metadata:  make(map[string]interface{}),
	}
	
	// System channel
	cs.channels[cs.config.SystemChannel] = &ChatChannel{
		ID:        generateChannelID(),
		Name:      cs.config.SystemChannel,
		Type:      "system",
		CreatedAt: time.Now(),
		Metadata:  make(map[string]interface{}),
	}
}

// JoinChannel adds a user to a chat channel
func (cs *ChatService) JoinChannel(ctx context.Context, channelName, userID, username string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	// Check if channel exists
	channel, exists := cs.channels[channelName]
	if !exists {
		return fmt.Errorf("channel %s does not exist", channelName)
	}
	
	// Create user session
	user := &ChatUser{
		UserID:     userID,
		Username:   username,
		Channel:    channelName,
		JoinedAt:   time.Now(),
		LastActive: time.Now(),
		IsMuted:    false,
	}
	
	cs.users[userID] = user
	channel.MemberCount++
	
	// Store in Redis for persistence
	cs.storeUserInRedis(ctx, user)
	
	// Send join notification
	joinMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: channel.ID,
		Channel:   channelName,
		UserID:    "system",
		Username:  "System",
		Message:   fmt.Sprintf("%s has joined the channel", username),
		Timestamp: time.Now().Unix(),
		Type:      "system",
	}
	
	cs.broadcastToChannel(ctx, channelName, joinMsg)
	
	return nil
}

// LeaveChannel removes a user from a chat channel
func (cs *ChatService) LeaveChannel(ctx context.Context, channelName, userID string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	user, exists := cs.users[userID]
	if !exists {
		return fmt.Errorf("user not found in channel")
	}
	
	// Send leave notification
	leaveMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: cs.channels[channelName].ID,
		Channel:   channelName,
		UserID:    "system",
		Username:  "System",
		Message:   fmt.Sprintf("%s has left the channel", user.Username),
		Timestamp: time.Now().Unix(),
		Type:      "system",
	}
	
	cs.broadcastToChannel(ctx, channelName, leaveMsg)
	
	// Remove user
	delete(cs.users, userID)
	
	// Update channel member count
	if channel, exists := cs.channels[channelName]; exists {
		channel.MemberCount--
	}
	
	// Remove from Redis
	cs.removeUserFromRedis(ctx, userID)
	
	return nil
}

// SendMessage sends a message to a chat channel
func (cs *ChatService) SendMessage(ctx context.Context, channelName, userID, username, message string) (*ChatMessage, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	// Check if user exists in channel
	user, exists := cs.users[userID]
	if !exists {
		return nil, fmt.Errorf("user not in channel")
	}
	
	// Check if user is muted
	if user.IsMuted {
		if user.MutedUntil.After(time.Now()) {
			return nil, fmt.Errorf("user is muted until %s", user.MutedUntil)
		}
		user.IsMuted = false
	}
	
	// Check cooldown
	if time.Since(user.LastActive).Seconds() < float64(cs.config.CooldownSeconds) {
		return nil, fmt.Errorf("please wait %d seconds between messages", cs.config.CooldownSeconds)
	}
	
	// Validate message length
	if len(message) > cs.config.MaxMessageLength {
		return nil, fmt.Errorf("message exceeds maximum length of %d characters", cs.config.MaxMessageLength)
	}
	
	if len(message) == 0 {
		return nil, fmt.Errorf("message cannot be empty")
	}
	
	// Filter profanity
	if cs.config.EnableProfanityFilter {
		message = cs.filterProfanity(message)
	}
	
	// Process emojis
	if cs.config.EnableEmojis {
		message = cs.processEmojis(message)
	}
	
	// Extract mentions
	var mentions []string
	if cs.config.EnableMentions {
		mentions = cs.extractMentions(message)
	}
	
	// Create message
	chatMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: cs.channels[channelName].ID,
		Channel:   channelName,
		UserID:    userID,
		Username:  username,
		Message:   message,
		Timestamp: time.Now().Unix(),
		Type:      "normal",
		Mentions:  mentions,
		Metadata:  make(map[string]interface{}),
	}
	
	// Update user's last active time
	user.LastActive = time.Now()
	
	// Store message in history
	cs.addToHistory(channelName, chatMsg)
	
	// Store in Redis
	cs.storeMessageInRedis(ctx, chatMsg)
	
	// Broadcast to channel
	cs.broadcastToChannel(ctx, channelName, chatMsg)
	
	// Send private messages for mentions
	if cs.config.EnableMentions && len(mentions) > 0 {
		cs.sendMentionNotifications(ctx, chatMsg, mentions)
	}
	
	return chatMsg, nil
}

// SendPrivateMessage sends a private message to a specific user
func (cs *ChatService) SendPrivateMessage(ctx context.Context, fromUserID, fromUsername, toUserID, toUsername, message string) (*ChatMessage, error) {
	// Validate message
	if len(message) > cs.config.MaxMessageLength {
		return nil, fmt.Errorf("message exceeds maximum length")
	}
	
	// Filter profanity
	if cs.config.EnableProfanityFilter {
		message = cs.filterProfanity(message)
	}
	
	// Create private channel ID
	privateChannelID := cs.getPrivateChannelID(fromUserID, toUserID)
	
	// Create message
	chatMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: privateChannelID,
		Channel:   "private",
		UserID:    fromUserID,
		Username:  fromUsername,
		Message:   message,
		Timestamp: time.Now().Unix(),
		Type:      "whisper",
		Metadata: map[string]interface{}{
			"to_user_id":   toUserID,
			"to_username":  toUsername,
			"from_user_id": fromUserID,
			"from_username": fromUsername,
		},
	}
	
	// Store in Redis
	cs.storePrivateMessageInRedis(ctx, privateChannelID, chatMsg)
	
	// Send to recipient if online
	if cs.isUserOnline(toUserID) {
		cs.sendToUser(ctx, toUserID, chatMsg)
	}
	
	// Send acknowledgment to sender
	cs.sendToUser(ctx, fromUserID, chatMsg)
	
	return chatMsg, nil
}

// GetChannelHistory retrieves message history for a channel
func (cs *ChatService) GetChannelHistory(ctx context.Context, channelName string, limit int) ([]*ChatMessage, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	history, exists := cs.messageHistory[channelName]
	if !exists {
		return []*ChatMessage{}, nil
	}
	
	if limit <= 0 || limit > len(history) {
		limit = len(history)
	}
	
	// Return most recent messages
	start := len(history) - limit
	if start < 0 {
		start = 0
	}
	
	return history[start:], nil
}

// GetOnlineUsers returns list of online users in a channel
func (cs *ChatService) GetOnlineUsers(ctx context.Context, channelName string) ([]*ChatUser, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	users := []*ChatUser{}
	for _, user := range cs.users {
		if user.Channel == channelName {
			users = append(users, user)
		}
	}
	
	return users, nil
}

// MuteUser mutes a user in a channel
func (cs *ChatService) MuteUser(ctx context.Context, channelName, userID string, duration time.Duration, reason string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	user, exists := cs.users[userID]
	if !exists {
		return fmt.Errorf("user not found")
	}
	
	user.IsMuted = true
	user.MutedUntil = time.Now().Add(duration)
	
	// Store mute in Redis
	cs.storeUserMute(ctx, userID, duration, reason)
	
	// Send mute notification
	muteMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: cs.channels[channelName].ID,
		Channel:   channelName,
		UserID:    "system",
		Username:  "System",
		Message:   fmt.Sprintf("%s has been muted for %s. Reason: %s", user.Username, duration, reason),
		Timestamp: time.Now().Unix(),
		Type:      "system",
	}
	
	cs.broadcastToChannel(ctx, channelName, muteMsg)
	
	return nil
}

// UnmuteUser unmutes a user in a channel
func (cs *ChatService) UnmuteUser(ctx context.Context, channelName, userID string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	user, exists := cs.users[userID]
	if !exists {
		return fmt.Errorf("user not found")
	}
	
	user.IsMuted = false
	user.MutedUntil = time.Time{}
	
	// Remove mute from Redis
	cs.removeUserMute(ctx, userID)
	
	// Send unmute notification
	unmuteMsg := &ChatMessage{
		ID:        generateMessageID(),
		ChannelID: cs.channels[channelName].ID,
		Channel:   channelName,
		UserID:    "system",
		Username:  "System",
		Message:   fmt.Sprintf("%s has been unmuted", user.Username),
		Timestamp: time.Now().Unix(),
		Type:      "system",
	}
	
	cs.broadcastToChannel(ctx, channelName, unmuteMsg)
	
	return nil
}

// CreateChannel creates a new chat channel (for guilds, parties, etc.)
func (cs *ChatService) CreateChannel(ctx context.Context, name, channelType string, metadata map[string]interface{}) (*ChatChannel, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	// Check if channel already exists
	if _, exists := cs.channels[name]; exists {
		return nil, fmt.Errorf("channel %s already exists", name)
	}
	
	channel := &ChatChannel{
		ID:        generateChannelID(),
		Name:      name,
		Type:      channelType,
		CreatedAt: time.Now(),
		MemberCount: 0,
		Metadata:  metadata,
	}
	
	cs.channels[name] = channel
	
	// Store in Redis
	cs.storeChannelInRedis(ctx, channel)
	
	return channel, nil
}

// DeleteChannel deletes a chat channel
func (cs *ChatService) DeleteChannel(ctx context.Context, channelName string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	// Prevent deletion of default channels
	if channelName == cs.config.GlobalChannel || channelName == cs.config.SystemChannel {
		return fmt.Errorf("cannot delete default channel")
	}
	
	// Remove all users from channel
	for userID, user := range cs.users {
		if user.Channel == channelName {
			delete(cs.users, userID)
		}
	}
	
	// Delete channel
	delete(cs.channels, channelName)
	delete(cs.messageHistory, channelName)
	
	// Remove from Redis
	cs.removeChannelFromRedis(ctx, channelName)
	
	return nil
}

// Announce sends a system announcement to all channels or specific channel
func (cs *ChatService) Announce(ctx context.Context, channelName, message string, isGlobal bool) error {
	announcement := &ChatMessage{
		ID:        generateMessageID(),
		Channel:   channelName,
		UserID:    "system",
		Username:  "System",
		Message:   message,
		Timestamp: time.Now().Unix(),
		Type:      "announcement",
	}
	
	if isGlobal {
		// Broadcast to all channels
		cs.mu.RLock()
		channels := make([]string, 0, len(cs.channels))
		for name := range cs.channels {
			channels = append(channels, name)
		}
		cs.mu.RUnlock()
		
		for _, chName := range channels {
			cs.broadcastToChannel(ctx, chName, announcement)
		}
	} else {
		// Broadcast to specific channel
		cs.broadcastToChannel(ctx, channelName, announcement)
	}
	
	return nil
}

// ========== PRIVATE HELPER METHODS ==========

// broadcastToChannel sends a message to all users in a channel
func (cs *ChatService) broadcastToChannel(ctx context.Context, channelName string, message *ChatMessage) {
	// Convert message to JSON
	msgJSON, err := json.Marshal(message)
	if err != nil {
		return
	}
	
	// Publish to Redis channel for this chat channel
	redisChannel := fmt.Sprintf("chat:%s", channelName)
	cs.redisClient.Publish(ctx, redisChannel, msgJSON)
}

// sendToUser sends a message directly to a specific user
func (cs *ChatService) sendToUser(ctx context.Context, userID string, message *ChatMessage) {
	msgJSON, err := json.Marshal(message)
	if err != nil {
		return
	}
	
	// Publish to user's private Redis channel
	userChannel := fmt.Sprintf("user:%s:chat", userID)
	cs.redisClient.Publish(ctx, userChannel, msgJSON)
}

// addToHistory adds a message to the channel history
func (cs *ChatService) addToHistory(channelName string, message *ChatMessage) {
	if _, exists := cs.messageHistory[channelName]; !exists {
		cs.messageHistory[channelName] = []*ChatMessage{}
	}
	
	history := cs.messageHistory[channelName]
	history = append(history, message)
	
	// Trim history if exceeds limit
	if len(history) > cs.config.MessageHistoryLimit {
		history = history[len(history)-cs.config.MessageHistoryLimit:]
	}
	
	cs.messageHistory[channelName] = history
}

// filterProfanity filters profane words from messages
func (cs *ChatService) filterProfanity(text string) string {
	// List of profane words (example - expand as needed)
	profanityList := []string{
		"badword1", "badword2", "curseword",
	}
	
	filtered := text
	for _, word := range profanityList {
		filtered = strings.ReplaceAll(filtered, word, strings.Repeat("*", len(word)))
		filtered = strings.ReplaceAll(filtered, strings.ToUpper(word), strings.Repeat("*", len(word)))
	}
	
	return filtered
}

// processEmojis converts emoji codes to actual emojis
func (cs *ChatService) processEmojis(text string) string {
	// Simple emoji mapping (expand as needed)
	emojis := map[string]string{
		":smile:": "😊",
		":laugh:": "😄",
		":sad:":   "😢",
		":heart:": "❤️",
		":fire:":  "🔥",
		":cool:":  "😎",
	}
	
	result := text
	for code, emoji := range emojis {
		result = strings.ReplaceAll(result, code, emoji)
	}
	
	return result
}

// extractMentions extracts @mentions from a message
func (cs *ChatService) extractMentions(text string) []string {
	mentions := []string{}
	words := strings.Fields(text)
	
	for _, word := range words {
		if strings.HasPrefix(word, "@") && len(word) > 1 {
			username := strings.TrimPrefix(word, "@")
			// Remove punctuation at the end
			username = strings.TrimRight(username, ".,!?;:")
			mentions = append(mentions, username)
		}
	}
	
	return mentions
}

// sendMentionNotifications sends notifications for mentioned users
func (cs *ChatService) sendMentionNotifications(ctx context.Context, message *ChatMessage, mentions []string) {
	for _, mention := range mentions {
		// Find user ID for mention
		for userID, user := range cs.users {
			if user.Username == mention {
				notification := &ChatMessage{
					ID:        generateMessageID(),
					Channel:   "private",
					UserID:    "system",
					Username:  "System",
					Message:   fmt.Sprintf("%s mentioned you in %s: %s", message.Username, message.Channel, message.Message),
					Timestamp: time.Now().Unix(),
					Type:      "mention",
					Metadata: map[string]interface{}{
						"original_message": message,
						"mentioned_by":     message.UserID,
					},
				}
				
				cs.sendToUser(ctx, userID, notification)
				break
			}
		}
	}
}

// getPrivateChannelID generates a private channel ID for two users
func (cs *ChatService) getPrivateChannelID(userID1, userID2 string) string {
	if userID1 < userID2 {
		return fmt.Sprintf("private:%s:%s", userID1, userID2)
	}
	return fmt.Sprintf("private:%s:%s", userID2, userID1)
}

// isUserOnline checks if a user is currently online
func (cs *ChatService) isUserOnline(userID string) bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	_, exists := cs.users[userID]
	return exists
}

// cleanupInactiveUsers removes inactive users periodically
func (cs *ChatService) cleanupInactiveUsers() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	
	for range ticker.C {
		cs.mu.Lock()
		now := time.Now()
		for userID, user := range cs.users {
			// Remove users inactive for more than 30 minutes
			if now.Sub(user.LastActive) > 30*time.Minute {
				delete(cs.users, userID)
			}
		}
		cs.mu.Unlock()
	}
}

// ========== REDIS STORAGE METHODS ==========

func (cs *ChatService) storeUserInRedis(ctx context.Context, user *ChatUser) {
	userKey := fmt.Sprintf("chat:user:%s", user.UserID)
	userJSON, _ := json.Marshal(user)
	cs.redisClient.Set(ctx, userKey, userJSON, 1*time.Hour)
}

func (cs *ChatService) removeUserFromRedis(ctx context.Context, userID string) {
	userKey := fmt.Sprintf("chat:user:%s", userID)
	cs.redisClient.Del(ctx, userKey)
}

func (cs *ChatService) storeMessageInRedis(ctx context.Context, message *ChatMessage) {
	messageKey := fmt.Sprintf("chat:history:%s", message.Channel)
	messageJSON, _ := json.Marshal(message)
	cs.redisClient.LPush(ctx, messageKey, messageJSON)
	cs.redisClient.LTrim(ctx, messageKey, 0, int64(cs.config.MessageHistoryLimit-1))
	cs.redisClient.Expire(ctx, messageKey, 24*time.Hour)
}

func (cs *ChatService) storePrivateMessageInRedis(ctx context.Context, privateChannelID string, message *ChatMessage) {
	key := fmt.Sprintf("chat:private:%s", privateChannelID)
	messageJSON, _ := json.Marshal(message)
	cs.redisClient.LPush(ctx, key, messageJSON)
	cs.redisClient.LTrim(ctx, key, 0, 99) // Keep last 100 private messages
	cs.redisClient.Expire(ctx, key, 7*24*time.Hour) // Keep for 7 days
}

func (cs *ChatService) storeChannelInRedis(ctx context.Context, channel *ChatChannel) {
	channelKey := fmt.Sprintf("chat:channel:%s", channel.Name)
	channelJSON, _ := json.Marshal(channel)
	cs.redisClient.Set(ctx, channelKey, channelJSON, 0)
}

func (cs *ChatService) removeChannelFromRedis(ctx context.Context, channelName string) {
	channelKey := fmt.Sprintf("chat:channel:%s", channelName)
	cs.redisClient.Del(ctx, channelKey)
}

func (cs *ChatService) storeUserMute(ctx context.Context, userID string, duration time.Duration, reason string) {
	muteKey := fmt.Sprintf("chat:mute:%s", userID)
	muteData := map[string]interface{}{
		"user_id": userID,
		"reason":  reason,
		"until":   time.Now().Add(duration).Unix(),
	}
	muteJSON, _ := json.Marshal(muteData)
	cs.redisClient.Set(ctx, muteKey, muteJSON, duration)
}

func (cs *ChatService) removeUserMute(ctx context.Context, userID string) {
	muteKey := fmt.Sprintf("chat:mute:%s", userID)
	cs.redisClient.Del(ctx, muteKey)
}

// ========== GENERATOR FUNCTIONS ==========

func generateChannelID() string {
	return fmt.Sprintf("chan_%d", time.Now().UnixNano())
}

func generateMessageID() string {
	return fmt.Sprintf("msg_%d", time.Now().UnixNano())
}

// ========== METRICS AND STATISTICS ==========

// GetChatStats returns statistics about the chat system
func (cs *ChatService) GetChatStats(ctx context.Context) map[string]interface{} {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	totalMessages := 0
	for _, history := range cs.messageHistory {
		totalMessages += len(history)
	}
	
	return map[string]interface{}{
		"total_channels":    len(cs.channels),
		"total_users":       len(cs.users),
		"total_messages":    totalMessages,
		"global_channel":    cs.config.GlobalChannel,
		"system_channel":    cs.config.SystemChannel,
		"message_history_limit": cs.config.MessageHistoryLimit,
		"max_message_length": cs.config.MaxMessageLength,
		"cooldown_seconds":  cs.config.CooldownSeconds,
	}
}

// GetChannelInfo returns information about a specific channel
func (cs *ChatService) GetChannelInfo(ctx context.Context, channelName string) (*ChatChannel, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	channel, exists := cs.channels[channelName]
	if !exists {
		return nil, fmt.Errorf("channel not found")
	}
	
	return channel, nil
}

// IsUserMuted checks if a user is muted
func (cs *ChatService) IsUserMuted(ctx context.Context, userID string) bool {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	user, exists := cs.users[userID]
	if !exists {
		return false
	}
	
	if user.IsMuted && user.MutedUntil.After(time.Now()) {
		return true
	}
	
	return false
}