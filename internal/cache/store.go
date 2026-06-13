// internal/cache/store.go
package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// GameStore handles real-time game state storage in Redis
type GameStore struct {
	redisClient *RedisClient
}

// Position represents a player's position in the world
type Position struct {
	X        float64   `json:"x"`
	Y        float64   `json:"y"`
	Zone     string    `json:"zone"`
	UpdateAt time.Time `json:"update_at"`
}

// SessionData represents a player's session information
type SessionData struct {
	SessionID   string    `json:"session_id"`
	PlayerID    string    `json:"player_id"`
	PlayerName  string    `json:"player_name"`
	ConnectedAt time.Time `json:"connected_at"`
	LastActive  time.Time `json:"last_active"`
	IPAddress   string    `json:"ip_address"`
	Position    Position  `json:"position"`
	HP          int       `json:"hp"`
	Mana        int       `json:"mana"`
	Level       int       `json:"level"`
}

// WorldState represents the current state of the game world
type WorldState struct {
	Timestamp   time.Time              `json:"timestamp"`
	Players     map[string]Position    `json:"players"`
	NPCs        map[string]Position    `json:"npcs"`
	Objects     map[string]interface{} `json:"objects"`
	Zones       map[string]int         `json:"zones"` // zone -> player count
}

// PlayerSnapshot represents a snapshot of player data for persistence
type PlayerSnapshot struct {
	PlayerID   string    `json:"player_id"`
	PlayerName string    `json:"player_name"`
	Position   Position  `json:"position"`
	HP         int       `json:"hp"`
	Mana       int       `json:"mana"`
	Level      int       `json:"level"`
	Exp        int       `json:"exp"`
	Gold       int       `json:"gold"`
	Timestamp  time.Time `json:"timestamp"`
}

// NewGameStore creates a new game store instance
func NewGameStore(redisClient *RedisClient) *GameStore {
	return &GameStore{
		redisClient: redisClient,
	}
}

// ========== SESSION MANAGEMENT ==========

// SaveSession saves a player session to Redis
func (s *GameStore) SaveSession(ctx context.Context, session *SessionData) error {
	key := fmt.Sprintf("session:%s", session.SessionID)
	
	// Set session with TTL of 30 minutes
	return s.redisClient.SetJSON(ctx, key, session, 30*time.Minute)
}

// GetSession retrieves a player session from Redis
func (s *GameStore) GetSession(ctx context.Context, sessionID string) (*SessionData, error) {
	key := fmt.Sprintf("session:%s", sessionID)
	
	var session SessionData
	if err := s.redisClient.GetJSON(ctx, key, &session); err != nil {
		return nil, err
	}
	
	return &session, nil
}

// DeleteSession removes a player session from Redis
func (s *GameStore) DeleteSession(ctx context.Context, sessionID string) error {
	key := fmt.Sprintf("session:%s", sessionID)
	return s.redisClient.Del(ctx, key)
}

// UpdateLastActive updates the last active timestamp for a session
func (s *GameStore) UpdateLastActive(ctx context.Context, sessionID string) error {
	session, err := s.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	
	session.LastActive = time.Now()
	return s.SaveSession(ctx, session)
}

// ========== PLAYER POSITION MANAGEMENT ==========

// UpdatePlayerPosition updates a player's position in real-time
func (s *GameStore) UpdatePlayerPosition(ctx context.Context, playerID string, pos Position) error {
	key := fmt.Sprintf("player:pos:%s", playerID)
	
	// Store position with TTL of 5 minutes (auto-cleanup if player disconnects)
	return s.redisClient.SetJSON(ctx, key, pos, 5*time.Minute)
}

// GetPlayerPosition retrieves a player's current position
func (s *GameStore) GetPlayerPosition(ctx context.Context, playerID string) (*Position, error) {
	key := fmt.Sprintf("player:pos:%s", playerID)
	
	var pos Position
	if err := s.redisClient.GetJSON(ctx, key, &pos); err != nil {
		return nil, err
	}
	
	return &pos, nil
}

// GetPlayersInZone returns all players in a specific zone
func (s *GameStore) GetPlayersInZone(ctx context.Context, zone string) ([]string, error) {
	key := fmt.Sprintf("zone:%s:players", zone)
	
	// Use Redis set to store players in zone
	players, err := s.redisClient.SMembers(ctx, key)
	if err != nil {
		return nil, err
	}
	
	return players, nil
}

// AddPlayerToZone adds a player to a zone
func (s *GameStore) AddPlayerToZone(ctx context.Context, zone, playerID string) error {
	key := fmt.Sprintf("zone:%s:players", zone)
	
	if err := s.redisClient.SAdd(ctx, key, playerID); err != nil {
		return err
	}
	
	// Set expiration for the zone set (clean up old zones)
	return s.redisClient.Expire(ctx, key, 10*time.Minute)
}

// RemovePlayerFromZone removes a player from a zone
func (s *GameStore) RemovePlayerFromZone(ctx context.Context, zone, playerID string) error {
	key := fmt.Sprintf("zone:%s:players", zone)
	return s.redisClient.SRem(ctx, key, playerID)
}

// GetNearbyPlayers returns players within a certain radius of a position
func (s *GameStore) GetNearbyPlayers(ctx context.Context, zone string, pos Position, radius float64) ([]string, error) {
	players, err := s.GetPlayersInZone(ctx, zone)
	if err != nil {
		return nil, err
	}
	
	nearby := []string{}
	
	for _, playerID := range players {
		playerPos, err := s.GetPlayerPosition(ctx, playerID)
		if err != nil {
			continue
		}
		
		// Calculate distance
		distance := calculateDistance(pos.X, pos.Y, playerPos.X, playerPos.Y)
		if distance <= radius {
			nearby = append(nearby, playerID)
		}
	}
	
	return nearby, nil
}

// ========== PLAYER STATUS MANAGEMENT ==========

// SetPlayerOnline marks a player as online
func (s *GameStore) SetPlayerOnline(ctx context.Context, playerID string, sessionData interface{}) error {
	key := fmt.Sprintf("online:%s", playerID)
	
	// Store online status with TTL of 1 minute (heartbeat)
	return s.redisClient.SetJSON(ctx, key, sessionData, 1*time.Minute)
}

// SetPlayerOffline marks a player as offline
func (s *GameStore) SetPlayerOffline(ctx context.Context, playerID string) error {
	key := fmt.Sprintf("online:%s", playerID)
	return s.redisClient.Del(ctx, key)
}

// IsPlayerOnline checks if a player is online
func (s *GameStore) IsPlayerOnline(ctx context.Context, playerID string) (bool, error) {
	key := fmt.Sprintf("online:%s", playerID)
	
	count, err := s.redisClient.Exists(ctx, key)
	if err != nil {
		return false, err
	}
	
	return count > 0, nil
}

// GetAllOnlinePlayers returns a list of all online players
func (s *GameStore) GetAllOnlinePlayers(ctx context.Context) ([]string, error) {
	pattern := "online:*"
	
	keys, err := s.redisClient.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}
	
	players := make([]string, len(keys))
	for i, key := range keys {
		// Extract player ID from "online:playerID" format
		if len(key) > 7 {
			players[i] = key[7:]
		}
	}
	
	return players, nil
}

// ========== WORLD STATE MANAGEMENT ==========

// SaveWorldState saves the current world state (periodic snapshot)
func (s *GameStore) SaveWorldState(ctx context.Context, state *WorldState) error {
	key := fmt.Sprintf("world:state:%d", state.Timestamp.Unix())
	
	// Store world state
	if err := s.redisClient.SetJSON(ctx, key, state, 1*time.Hour); err != nil {
		return err
	}
	
	// Update latest world state pointer
	latestKey := "world:state:latest"
	return s.redisClient.SetJSON(ctx, latestKey, state, 5*time.Minute)
}

// GetLatestWorldState retrieves the latest world state
func (s *GameStore) GetLatestWorldState(ctx context.Context) (*WorldState, error) {
	key := "world:state:latest"
	
	var state WorldState
	if err := s.redisClient.GetJSON(ctx, key, &state); err != nil {
		return nil, err
	}
	
	return &state, nil
}

// UpdateWorldStats updates real-time world statistics
func (s *GameStore) UpdateWorldStats(ctx context.Context, stats map[string]interface{}) error {
	key := "world:stats"
	
	return s.redisClient.HSet(ctx, key, flattenMap(stats)...)
}

// GetWorldStats retrieves world statistics
func (s *GameStore) GetWorldStats(ctx context.Context) (map[string]string, error) {
	key := "world:stats"
	
	return s.redisClient.HGetAll(ctx, key)
}

// ========== PLAYER SNAPSHOT MANAGEMENT ==========

// SavePlayerSnapshot saves a periodic snapshot of player data
func (s *GameStore) SavePlayerSnapshot(ctx context.Context, snapshot *PlayerSnapshot) error {
	key := fmt.Sprintf("player:snapshot:%s:%d", snapshot.PlayerID, snapshot.Timestamp.Unix())
	
	// Store snapshot with TTL of 1 hour
	if err := s.redisClient.SetJSON(ctx, key, snapshot, 1*time.Hour); err != nil {
		return err
	}
	
	// Add to player's snapshot list
	listKey := fmt.Sprintf("player:snapshots:%s", snapshot.PlayerID)
	if err := s.redisClient.LPush(ctx, listKey, key); err != nil {
		return err
	}
	
	// Keep only last 100 snapshots per player
	return s.redisClient.LTrim(ctx, listKey, 0, 99)
}

// GetLatestPlayerSnapshot retrieves the latest snapshot for a player
func (s *GameStore) GetLatestPlayerSnapshot(ctx context.Context, playerID string) (*PlayerSnapshot, error) {
	listKey := fmt.Sprintf("player:snapshots:%s", playerID)
	
	// Get latest snapshot key
	keys, err := s.redisClient.LRange(ctx, listKey, 0, 0)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	
	var snapshot PlayerSnapshot
	if err := s.redisClient.GetJSON(ctx, keys[0], &snapshot); err != nil {
		return nil, err
	}
	
	return &snapshot, nil
}

// ========== AGGREGATED PLAYER DATA ==========

// SavePlayerStats saves aggregated player statistics
func (s *GameStore) SavePlayerStats(ctx context.Context, playerID string, stats map[string]interface{}) error {
	key := fmt.Sprintf("player:stats:%s", playerID)
	
	return s.redisClient.HSet(ctx, key, flattenMap(stats)...)
}

// GetPlayerStats retrieves aggregated player statistics
func (s *GameStore) GetPlayerStats(ctx context.Context, playerID string) (map[string]string, error) {
	key := fmt.Sprintf("player:stats:%s", playerID)
	
	return s.redisClient.HGetAll(ctx, key)
}

// IncrementPlayerStat increments a player stat
func (s *GameStore) IncrementPlayerStat(ctx context.Context, playerID, stat string, increment int64) error {
	key := fmt.Sprintf("player:stats:%s", playerID)
	
	return s.redisClient.HIncrBy(ctx, key, stat, increment)
}

// ========== GUILD MANAGEMENT ==========

// AddPlayerToGuild adds a player to a guild
func (s *GameStore) AddPlayerToGuild(ctx context.Context, guildID, playerID string) error {
	guildKey := fmt.Sprintf("guild:%s:members", guildID)
	playerKey := fmt.Sprintf("player:%s:guild", playerID)
	
	// Use pipeline for atomic operation
	pipe := s.redisClient.Pipeline()
	pipe.SAdd(ctx, guildKey, playerID)
	pipe.Set(ctx, playerKey, guildID, 0)
	
	_, err := pipe.Exec(ctx)
	return err
}

// RemovePlayerFromGuild removes a player from a guild
func (s *GameStore) RemovePlayerFromGuild(ctx context.Context, guildID, playerID string) error {
	guildKey := fmt.Sprintf("guild:%s:members", guildID)
	playerKey := fmt.Sprintf("player:%s:guild", playerID)
	
	pipe := s.redisClient.Pipeline()
	pipe.SRem(ctx, guildKey, playerID)
	pipe.Del(ctx, playerKey)
	
	_, err := pipe.Exec(ctx)
	return err
}

// GetGuildMembers returns all members of a guild
func (s *GameStore) GetGuildMembers(ctx context.Context, guildID string) ([]string, error) {
	key := fmt.Sprintf("guild:%s:members", guildID)
	
	return s.redisClient.SMembers(ctx, key)
}

// GetPlayerGuild returns the guild ID of a player
func (s *GameStore) GetPlayerGuild(ctx context.Context, playerID string) (string, error) {
	key := fmt.Sprintf("player:%s:guild", playerID)
	
	return s.redisClient.Get(ctx, key)
}

// ========== PARTY MANAGEMENT ==========

// CreateParty creates a new party
func (s *GameStore) CreateParty(ctx context.Context, partyID, leaderID string) error {
	key := fmt.Sprintf("party:%s", partyID)
	
	party := map[string]interface{}{
		"leader":   leaderID,
		"members":  []string{leaderID},
		"created":  time.Now().Unix(),
	}
	
	return s.redisClient.SetJSON(ctx, key, party, 1*time.Hour)
}

// AddToParty adds a player to a party
func (s *GameStore) AddToParty(ctx context.Context, partyID, playerID string) error {
	key := fmt.Sprintf("party:%s", partyID)
	
	// Get current party
	var party map[string]interface{}
	if err := s.redisClient.GetJSON(ctx, key, &party); err != nil {
		return err
	}
	
	// Add member
	members, ok := party["members"].([]interface{})
	if ok {
		members = append(members, playerID)
		party["members"] = members
	}
	
	return s.redisClient.SetJSON(ctx, key, party, 1*time.Hour)
}

// RemoveFromParty removes a player from a party
func (s *GameStore) RemoveFromParty(ctx context.Context, partyID, playerID string) error {
	key := fmt.Sprintf("party:%s", partyID)
	
	var party map[string]interface{}
	if err := s.redisClient.GetJSON(ctx, key, &party); err != nil {
		return err
	}
	
	// Remove member
	members, ok := party["members"].([]interface{})
	if ok {
		newMembers := []interface{}{}
		for _, m := range members {
			if m != playerID {
				newMembers = append(newMembers, m)
			}
		}
		party["members"] = newMembers
	}
	
	// Delete party if empty
	if len(newMembers) == 0 {
		return s.redisClient.Del(ctx, key)
	}
	
	return s.redisClient.SetJSON(ctx, key, party, 1*time.Hour)
}

// GetParty returns party information
func (s *GameStore) GetParty(ctx context.Context, partyID string) (map[string]interface{}, error) {
	key := fmt.Sprintf("party:%s", partyID)
	
	var party map[string]interface{}
	if err := s.redisClient.GetJSON(ctx, key, &party); err != nil {
		return nil, err
	}
	
	return party, nil
}

// ========== INSTANCE MANAGEMENT ==========

// CreateInstance creates a new instance of a zone/dungeon
func (s *GameStore) CreateInstance(ctx context.Context, instanceID, zoneID string) error {
	key := fmt.Sprintf("instance:%s", instanceID)
	
	instance := map[string]interface{}{
		"zone_id":   zoneID,
		"created":   time.Now().Unix(),
		"players":   []string{},
		"expires":   time.Now().Add(30 * time.Minute).Unix(),
	}
	
	return s.redisClient.SetJSON(ctx, key, instance, 30*time.Minute)
}

// AddPlayerToInstance adds a player to an instance
func (s *GameStore) AddPlayerToInstance(ctx context.Context, instanceID, playerID string) error {
	key := fmt.Sprintf("instance:%s", instanceID)
	
	var instance map[string]interface{}
	if err := s.redisClient.GetJSON(ctx, key, &instance); err != nil {
		return err
	}
	
	players, ok := instance["players"].([]interface{})
	if ok {
		players = append(players, playerID)
		instance["players"] = players
	}
	
	return s.redisClient.SetJSON(ctx, key, instance, 0)
}

// RemovePlayerFromInstance removes a player from an instance
func (s *GameStore) RemovePlayerFromInstance(ctx context.Context, instanceID, playerID string) error {
	key := fmt.Sprintf("instance:%s", instanceID)
	
	var instance map[string]interface{}
	if err := s.redisClient.GetJSON(ctx, key, &instance); err != nil {
		return err
	}
	
	players, ok := instance["players"].([]interface{})
	if ok {
		newPlayers := []interface{}{}
		for _, p := range players {
			if p != playerID {
				newPlayers = append(newPlayers, p)
			}
		}
		instance["players"] = newPlayers
	}
	
	// Delete instance if empty
	if len(newPlayers) == 0 {
		return s.redisClient.Del(ctx, key)
	}
	
	return s.redisClient.SetJSON(ctx, key, instance, 0)
}

// ========== LEADERBOARD MANAGEMENT ==========

// UpdateLeaderboardScore updates a player's score in a leaderboard
func (s *GameStore) UpdateLeaderboardScore(ctx context.Context, leaderboardID, playerID string, score float64) error {
	key := fmt.Sprintf("leaderboard:%s", leaderboardID)
	
	return s.redisClient.ZAdd(ctx, key, redis.Z{
		Score:  score,
		Member: playerID,
	})
}

// GetLeaderboardRank returns a player's rank in a leaderboard
func (s *GameStore) GetLeaderboardRank(ctx context.Context, leaderboardID, playerID string) (int64, error) {
	key := fmt.Sprintf("leaderboard:%s", leaderboardID)
	
	rank, err := s.redisClient.ZRevRank(ctx, key, playerID)
	if err == redis.Nil {
		return -1, nil
	}
	
	return rank + 1, err
}

// GetLeaderboardTop returns top players from a leaderboard
func (s *GameStore) GetLeaderboardTop(ctx context.Context, leaderboardID string, limit int64) ([]redis.Z, error) {
	key := fmt.Sprintf("leaderboard:%s", leaderboardID)
	
	return s.redisClient.ZRevRangeWithScores(ctx, key, 0, limit-1)
}

// ========== COOLDOWN MANAGEMENT ==========

// SetCooldown sets a cooldown for a player action
func (s *GameStore) SetCooldown(ctx context.Context, playerID, action string, duration time.Duration) error {
	key := fmt.Sprintf("cooldown:%s:%s", playerID, action)
	
	return s.redisClient.Set(ctx, key, time.Now().Unix(), duration)
}

// CheckCooldown checks if a player action is on cooldown
func (s *GameStore) CheckCooldown(ctx context.Context, playerID, action string) (bool, error) {
	key := fmt.Sprintf("cooldown:%s:%s", playerID, action)
	
	exists, err := s.redisClient.Exists(ctx, key)
	if err != nil {
		return false, err
	}
	
	return exists > 0, nil
}

// GetCooldownRemaining returns remaining cooldown time
func (s *GameStore) GetCooldownRemaining(ctx context.Context, playerID, action string) (time.Duration, error) {
	key := fmt.Sprintf("cooldown:%s:%s", playerID, action)
	
	ttl, err := s.redisClient.TTL(ctx, key)
	if err != nil {
		return 0, err
	}
	
	if ttl < 0 {
		return 0, nil
	}
	
	return ttl, nil
}

// ========== TEMPORARY DATA MANAGEMENT ==========

// SetTemp stores temporary data with TTL
func (s *GameStore) SetTemp(ctx context.Context, key string, data interface{}, ttl time.Duration) error {
	fullKey := fmt.Sprintf("temp:%s", key)
	
	return s.redisClient.SetJSON(ctx, fullKey, data, ttl)
}

// GetTemp retrieves temporary data
func (s *GameStore) GetTemp(ctx context.Context, key string, dest interface{}) error {
	fullKey := fmt.Sprintf("temp:%s", key)
	
	return s.redisClient.GetJSON(ctx, fullKey, dest)
}

// DeleteTemp deletes temporary data
func (s *GameStore) DeleteTemp(ctx context.Context, key string) error {
	fullKey := fmt.Sprintf("temp:%s", key)
	
	return s.redisClient.Del(ctx, fullKey)
}

// ========== HELPER FUNCTIONS ==========

// flattenMap converts a map to a slice of alternating keys and values
func flattenMap(m map[string]interface{}) []interface{} {
	result := make([]interface{}, 0, len(m)*2)
	
	for k, v := range m {
		result = append(result, k, v)
	}
	
	return result
}

// calculateDistance calculates Euclidean distance between two points
func calculateDistance(x1, y1, x2, y2 float64) float64 {
	dx := x2 - x1
	dy := y2 - y1
	return dx*dx + dy*dy
}

// ========== CLEANUP OPERATIONS ==========

// CleanupStaleData removes stale data from Redis
func (s *GameStore) CleanupStaleData(ctx context.Context) error {
	// Clean up stale online status
	pattern := "online:*"
	keys, err := s.redisClient.Keys(ctx, pattern)
	if err != nil {
		return err
	}
	
	for _, key := range keys {
		// Check if key has expired TTL
		ttl, err := s.redisClient.TTL(ctx, key)
		if err == nil && ttl < 0 {
			// Key exists but no TTL - add TTL
			s.redisClient.Expire(ctx, key, 1*time.Minute)
		}
	}
	
	// Clean up stale zones
	zonePattern := "zone:*:players"
	zoneKeys, err := s.redisClient.Keys(ctx, zonePattern)
	if err != nil {
		return err
	}
	
	for _, key := range zoneKeys {
		// Get zone size
		size, err := s.redisClient.SCard(ctx, key)
		if err == nil && size == 0 {
			// Delete empty zones
			s.redisClient.Del(ctx, key)
		}
	}
	
	return nil
}