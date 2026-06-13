// internal/services/world/zone.go
package world

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// ZoneManager manages all game zones and their instances
type ZoneManager struct {
	redisClient  *redis.Client
	config       *ZoneConfig
	zones        map[string]*Zone
	instances    map[string]*ZoneInstance
	playerZones  map[string]string // playerID -> zoneID
	mu           sync.RWMutex
	eventBus     chan *ZoneEvent
	stopChan     chan struct{}
}

// ZoneConfig holds configuration for zone management
type ZoneConfig struct {
	MaxZones            int           // Maximum number of zones
	MaxInstancesPerZone int           // Maximum instances per zone
	InstanceTimeout     time.Duration // How long to keep empty instances
	ChunkSize           float64       // Size of each chunk in the grid
	LoadDistance        int           // Number of chunks to load around player
	UnloadDistance      int           // Distance to unload chunks
	EnableInstancing    bool          // Enable zone instancing for dungeons
	EnableChunking      bool          // Enable chunk-based loading
	SaveInterval        time.Duration // How often to save zone states
}

// Zone represents a game zone/area in the world
type Zone struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Type             string                 `json:"type"` // overworld, dungeon, raid, pvp, city
	Description      string                 `json:"description"`
	MinLevel         int                    `json:"min_level"`
	MaxLevel         int                    `json:"max_level"`
	RecommendedLevel int                    `json:"recommended_level"`
	MaxPlayers       int                    `json:"max_players"`
	Width            float64                `json:"width"`
	Height           float64                `json:"height"`
	IsPvP            bool                   `json:"is_pvp"`
	IsSafeZone       bool                   `json:"is_safe_zone"`
	IsInstance       bool                   `json:"is_instance"`
	CanMount         bool                   `json:"can_mount"`
	CanFly           bool                   `json:"can_fly"`
	Weather          string                 `json:"weather"`
	Ambience         string                 `json:"ambience"`
	Music            string                 `json:"music"`
	Background       string                 `json:"background"`
	SpawnPoints      []Position             `json:"spawn_points"`
	Teleports        []TeleportLink         `json:"teleports"`
	Restrictions     ZoneRestrictions       `json:"restrictions"`
	Metadata         map[string]interface{} `json:"metadata"`
	CreatedAt        time.Time              `json:"created_at"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

// ZoneInstance represents a specific instance of a zone (for dungeons/raids)
type ZoneInstance struct {
	ID           string                 `json:"id"`
	ZoneID       string                 `json:"zone_id"`
	InstanceType string                 `json:"instance_type"` // public, private, raid, dungeon
	OwnerID      string                 `json:"owner_id"`
	Members      map[string]bool        `json:"members"`
	CreatedAt    time.Time              `json:"created_at"`
	ExpiresAt    time.Time              `json:"expires_at"`
	IsActive     bool                   `json:"is_active"`
	PlayerCount  int                    `json:"player_count"`
	MaxPlayers   int                    `json:"max_players"`
	Metadata     map[string]interface{} `json:"metadata"`
}

// ZoneRestrictions defines restrictions for a zone
type ZoneRestrictions struct {
	RequiredLevel     int      `json:"required_level"`
	RequiredQuest     string   `json:"required_quest"`
	RequiredItems     []string `json:"required_items"`
	ForbiddenItems    []string `json:"forbidden_items"`
	ForbiddenSkills   []string `json:"forbidden_skills"`
	AllowedClasses    []string `json:"allowed_classes"`
	MinPartySize      int      `json:"min_party_size"`
	MaxPartySize      int      `json:"max_party_size"`
	RequiresGuild     bool     `json:"requires_guild"`
	RequiresRaid      bool     `json:"requires_raid"`
}

// TeleportLink defines a teleport connection between zones
type TeleportLink struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	TargetZoneID string   `json:"target_zone_id"`
	TargetX      float64  `json:"target_x"`
	TargetY      float64  `json:"target_y"`
	TargetZ      float64  `json:"target_z"`
	Position     Position `json:"position"`
	Cost         int      `json:"cost"`
	RequiredLevel int     `json:"required_level"`
	Cooldown     int      `json:"cooldown"` // seconds
}

// Chunk represents a portion of a zone for efficient loading
type Chunk struct {
	ID         string                 `json:"id"`
	ZoneID     string                 `json:"zone_id"`
	X          int                    `json:"x"`
	Y          int                    `json:"y"`
	Width      float64                `json:"width"`
	Height     float64                `json:"height"`
	Players    map[string]bool        `json:"players"`
	NPCs       map[string]bool        `json:"npcs"`
	Objects    map[string]bool        `json:"objects"`
	IsLoaded   bool                   `json:"is_loaded"`
	LastAccess time.Time              `json:"last_access"`
	Metadata   map[string]interface{} `json:"metadata"`
}

// ZoneEvent represents an event happening in a zone
type ZoneEvent struct {
	ID         string                 `json:"id"`
	Type       string                 `json:"type"`
	ZoneID     string                 `json:"zone_id"`
	InstanceID string                 `json:"instance_id,omitempty"`
	PlayerID   string                 `json:"player_id,omitempty"`
	TargetID   string                 `json:"target_id,omitempty"`
	Position   Position               `json:"position,omitempty"`
	Data       map[string]interface{} `json:"data"`
	Timestamp  time.Time              `json:"timestamp"`
}

// ZoneStats contains statistics for a zone
type ZoneStats struct {
	ZoneID         string    `json:"zone_id"`
	PlayerCount    int       `json:"player_count"`
	InstanceCount  int       `json:"instance_count"`
	TotalNPCs      int       `json:"total_npcs"`
	ActiveChunks   int       `json:"active_chunks"`
	MessagesPerSec float64   `json:"messages_per_sec"`
	LastUpdated    time.Time `json:"last_updated"`
}

// DefaultZoneConfig returns default zone configuration
func DefaultZoneConfig() *ZoneConfig {
	return &ZoneConfig{
		MaxZones:            100,
		MaxInstancesPerZone: 50,
		InstanceTimeout:     30 * time.Minute,
		ChunkSize:           100.0,
		LoadDistance:        2,
		UnloadDistance:      3,
		EnableInstancing:    true,
		EnableChunking:      true,
		SaveInterval:        5 * time.Minute,
	}
}

// NewZoneManager creates a new zone manager
func NewZoneManager(redisClient *redis.Client, config *ZoneConfig) *ZoneManager {
	if config == nil {
		config = DefaultZoneConfig()
	}
	
	return &ZoneManager{
		redisClient: redisClient,
		config:      config,
		zones:       make(map[string]*Zone),
		instances:   make(map[string]*ZoneInstance),
		playerZones: make(map[string]string),
		eventBus:    make(chan *ZoneEvent, 1000),
		stopChan:    make(chan struct{}),
	}
}

// Start starts the zone manager
func (zm *ZoneManager) Start(ctx context.Context) error {
	// Load zones from database
	if err := zm.loadZones(ctx); err != nil {
		return fmt.Errorf("failed to load zones: %w", err)
	}
	
	// Start event processor
	go zm.processEvents(ctx)
	
	// Start instance cleanup
	go zm.cleanupInstances(ctx)
	
	// Start chunk unloader
	if zm.config.EnableChunking {
		go zm.unloadInactiveChunks(ctx)
	}
	
	return nil
}

// Stop stops the zone manager
func (zm *ZoneManager) Stop() {
	close(zm.stopChan)
}

// CreateZone creates a new zone
func (zm *ZoneManager) CreateZone(ctx context.Context, zone *Zone) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	if len(zm.zones) >= zm.config.MaxZones {
		return fmt.Errorf("maximum number of zones reached")
	}
	
	if _, exists := zm.zones[zone.ID]; exists {
		return fmt.Errorf("zone %s already exists", zone.ID)
	}
	
	zone.CreatedAt = time.Now()
	zone.UpdatedAt = time.Now()
	
	zm.zones[zone.ID] = zone
	
	// Store in database
	return zm.saveZone(ctx, zone)
}

// GetZone retrieves a zone by ID
func (zm *ZoneManager) GetZone(zoneID string) (*Zone, error) {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	zone, exists := zm.zones[zoneID]
	if !exists {
		return nil, fmt.Errorf("zone %s not found", zoneID)
	}
	
	return zone, nil
}

// GetZoneByName retrieves a zone by name
func (zm *ZoneManager) GetZoneByName(name string) (*Zone, error) {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	for _, zone := range zm.zones {
		if zone.Name == name {
			return zone, nil
		}
	}
	
	return nil, fmt.Errorf("zone %s not found", name)
}

// GetAllZones returns all zones
func (zm *ZoneManager) GetAllZones() []*Zone {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	zones := make([]*Zone, 0, len(zm.zones))
	for _, zone := range zm.zones {
		zones = append(zones, zone)
	}
	
	return zones
}

// UpdateZone updates zone information
func (zm *ZoneManager) UpdateZone(ctx context.Context, zone *Zone) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	existing, exists := zm.zones[zone.ID]
	if !exists {
		return fmt.Errorf("zone %s not found", zone.ID)
	}
	
	zone.CreatedAt = existing.CreatedAt
	zone.UpdatedAt = time.Now()
	
	zm.zones[zone.ID] = zone
	
	return zm.saveZone(ctx, zone)
}

// DeleteZone deletes a zone
func (zm *ZoneManager) DeleteZone(ctx context.Context, zoneID string) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	if _, exists := zm.zones[zoneID]; !exists {
		return fmt.Errorf("zone %s not found", zoneID)
	}
	
	delete(zm.zones, zoneID)
	
	// Delete from database
	return zm.deleteZone(ctx, zoneID)
}

// ========== ZONE INSTANCE MANAGEMENT ==========

// CreateInstance creates a new instance of a zone
func (zm *ZoneManager) CreateInstance(ctx context.Context, zoneID, ownerID, instanceType string, maxPlayers int) (*ZoneInstance, error) {
	if !zm.config.EnableInstancing {
		return nil, fmt.Errorf("instancing is disabled")
	}
	
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	zone, exists := zm.zones[zoneID]
	if !exists {
		return nil, fmt.Errorf("zone %s not found", zoneID)
	}
	
	if !zone.IsInstance && instanceType != "public" {
		return nil, fmt.Errorf("zone %s does not support instancing", zoneID)
	}
	
	// Check instance limit
	instanceCount := 0
	for _, inst := range zm.instances {
		if inst.ZoneID == zoneID && inst.IsActive {
			instanceCount++
		}
	}
	
	if instanceCount >= zm.config.MaxInstancesPerZone {
		return nil, fmt.Errorf("maximum instances reached for zone %s", zoneID)
	}
	
	instance := &ZoneInstance{
		ID:           generateInstanceID(),
		ZoneID:       zoneID,
		InstanceType: instanceType,
		OwnerID:      ownerID,
		Members:      make(map[string]bool),
		CreatedAt:    time.Now(),
		ExpiresAt:    time.Now().Add(zm.config.InstanceTimeout),
		IsActive:     true,
		PlayerCount:  0,
		MaxPlayers:   maxPlayers,
		Metadata:     make(map[string]interface{}),
	}
	
	if ownerID != "" {
		instance.Members[ownerID] = true
		instance.PlayerCount = 1
	}
	
	zm.instances[instance.ID] = instance
	
	// Store in Redis
	zm.saveInstance(ctx, instance)
	
	return instance, nil
}

// GetInstance retrieves a zone instance
func (zm *ZoneManager) GetInstance(instanceID string) (*ZoneInstance, error) {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	instance, exists := zm.instances[instanceID]
	if !exists {
		return nil, fmt.Errorf("instance %s not found", instanceID)
	}
	
	return instance, nil
}

// JoinInstance adds a player to a zone instance
func (zm *ZoneManager) JoinInstance(ctx context.Context, instanceID, playerID string) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	instance, exists := zm.instances[instanceID]
	if !exists {
		return fmt.Errorf("instance %s not found", instanceID)
	}
	
	if !instance.IsActive {
		return fmt.Errorf("instance %s is not active", instanceID)
	}
	
	if time.Now().After(instance.ExpiresAt) {
		return fmt.Errorf("instance %s has expired", instanceID)
	}
	
	if instance.PlayerCount >= instance.MaxPlayers {
		return fmt.Errorf("instance %s is full", instanceID)
	}
	
	if instance.Members[playerID] {
		return fmt.Errorf("player already in instance")
	}
	
	instance.Members[playerID] = true
	instance.PlayerCount++
	
	zm.playerZones[playerID] = instanceID
	
	// Refresh expiration
	instance.ExpiresAt = time.Now().Add(zm.config.InstanceTimeout)
	
	zm.saveInstance(ctx, instance)
	
	// Emit join event
	zm.emitEvent(&ZoneEvent{
		Type:       "player_join_instance",
		ZoneID:     instance.ZoneID,
		InstanceID: instanceID,
		PlayerID:   playerID,
		Timestamp:  time.Now(),
	})
	
	return nil
}

// LeaveInstance removes a player from a zone instance
func (zm *ZoneManager) LeaveInstance(ctx context.Context, instanceID, playerID string) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	instance, exists := zm.instances[instanceID]
	if !exists {
		return fmt.Errorf("instance %s not found", instanceID)
	}
	
	if !instance.Members[playerID] {
		return fmt.Errorf("player not in instance")
	}
	
	delete(instance.Members, playerID)
	instance.PlayerCount--
	
	delete(zm.playerZones, playerID)
	
	// If instance is empty, mark for cleanup
	if instance.PlayerCount == 0 {
		instance.ExpiresAt = time.Now().Add(5 * time.Minute)
	}
	
	zm.saveInstance(ctx, instance)
	
	// Emit leave event
	zm.emitEvent(&ZoneEvent{
		Type:       "player_leave_instance",
		ZoneID:     instance.ZoneID,
		InstanceID: instanceID,
		PlayerID:   playerID,
		Timestamp:  time.Now(),
	})
	
	return nil
}

// GetPlayerInstance returns the instance a player is in
func (zm *ZoneManager) GetPlayerInstance(playerID string) (*ZoneInstance, error) {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	instanceID, exists := zm.playerZones[playerID]
	if !exists {
		return nil, nil
	}
	
	return zm.instances[instanceID], nil
}

// ========== TELEPORT MANAGEMENT ==========

// AddTeleport adds a teleport link to a zone
func (zm *ZoneManager) AddTeleport(ctx context.Context, zoneID string, teleport *TeleportLink) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	zone, exists := zm.zones[zoneID]
	if !exists {
		return fmt.Errorf("zone %s not found", zoneID)
	}
	
	teleport.ID = generateTeleportID()
	zone.Teleports = append(zone.Teleports, *teleport)
	zone.UpdatedAt = time.Now()
	
	return zm.saveZone(ctx, zone)
}

// RemoveTeleport removes a teleport link from a zone
func (zm *ZoneManager) RemoveTeleport(ctx context.Context, zoneID, teleportID string) error {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	zone, exists := zm.zones[zoneID]
	if !exists {
		return fmt.Errorf("zone %s not found", zoneID)
	}
	
	for i, tp := range zone.Teleports {
		if tp.ID == teleportID {
			zone.Teleports = append(zone.Teleports[:i], zone.Teleports[i+1:]...)
			zone.UpdatedAt = time.Now()
			return zm.saveZone(ctx, zone)
		}
	}
	
	return fmt.Errorf("teleport %s not found", teleportID)
}

// TeleportPlayer teleports a player between zones
func (zm *ZoneManager) TeleportPlayer(ctx context.Context, playerID, fromZoneID, toZoneID string, position Position) error {
	// Validate target zone
	targetZone, err := zm.GetZone(toZoneID)
	if err != nil {
		return err
	}
	
	// Check zone restrictions
	if err := zm.checkZoneRestrictions(targetZone, playerID); err != nil {
		return err
	}
	
	// Emit teleport event
	zm.emitEvent(&ZoneEvent{
		Type:     "player_teleport",
		ZoneID:   toZoneID,
		PlayerID: playerID,
		Position: position,
		Data: map[string]interface{}{
			"from_zone": fromZoneID,
		},
		Timestamp: time.Now(),
	})
	
	return nil
}

// ========== CHUNK MANAGEMENT ==========

// GetChunk returns the chunk at the specified coordinates
func (zm *ZoneManager) GetChunk(zoneID string, x, y int) *Chunk {
	if !zm.config.EnableChunking {
		return nil
	}
	
	// This would load or create chunk from storage
	// Simplified implementation
	chunkID := fmt.Sprintf("%s:%d:%d", zoneID, x, y)
	
	return &Chunk{
		ID:         chunkID,
		ZoneID:     zoneID,
		X:          x,
		Y:          y,
		Width:      zm.config.ChunkSize,
		Height:     zm.config.ChunkSize,
		Players:    make(map[string]bool),
		NPCs:       make(map[string]bool),
		Objects:    make(map[string]bool),
		IsLoaded:   false,
		LastAccess: time.Now(),
	}
}

// GetChunkAtPosition returns the chunk containing the given position
func (zm *ZoneManager) GetChunkAtPosition(zoneID string, pos Position) *Chunk {
	if !zm.config.EnableChunking {
		return nil
	}
	
	chunkX := int(math.Floor(pos.X / zm.config.ChunkSize))
	chunkY := int(math.Floor(pos.Y / zm.config.ChunkSize))
	
	return zm.GetChunk(zoneID, chunkX, chunkY)
}

// LoadChunk loads a chunk into memory
func (zm *ZoneManager) LoadChunk(ctx context.Context, chunk *Chunk) error {
	if chunk.IsLoaded {
		return nil
	}
	
	// Load chunk data from storage
	chunk.IsLoaded = true
	chunk.LastAccess = time.Now()
	
	// Emit chunk load event
	zm.emitEvent(&ZoneEvent{
		Type:   "chunk_loaded",
		ZoneID: chunk.ZoneID,
		Data: map[string]interface{}{
			"chunk_x": chunk.X,
			"chunk_y": chunk.Y,
		},
		Timestamp: time.Now(),
	})
	
	return nil
}

// UnloadChunk unloads a chunk from memory
func (zm *ZoneManager) UnloadChunk(ctx context.Context, chunk *Chunk) error {
	if !chunk.IsLoaded {
		return nil
	}
	
	// Save chunk data to storage
	chunk.IsLoaded = false
	
	// Emit chunk unload event
	zm.emitEvent(&ZoneEvent{
		Type:   "chunk_unloaded",
		ZoneID: chunk.ZoneID,
		Data: map[string]interface{}{
			"chunk_x": chunk.X,
			"chunk_y": chunk.Y,
		},
		Timestamp: time.Now(),
	})
	
	return nil
}

// GetSurroundingChunks returns chunks surrounding a position
func (zm *ZoneManager) GetSurroundingChunks(zoneID string, pos Position) []*Chunk {
	if !zm.config.EnableChunking {
		return nil
	}
	
	centerX := int(math.Floor(pos.X / zm.config.ChunkSize))
	centerY := int(math.Floor(pos.Y / zm.config.ChunkSize))
	
	chunks := make([]*Chunk, 0)
	
	for dx := -zm.config.LoadDistance; dx <= zm.config.LoadDistance; dx++ {
		for dy := -zm.config.LoadDistance; dy <= zm.config.LoadDistance; dy++ {
			chunk := zm.GetChunk(zoneID, centerX+dx, centerY+dy)
			chunks = append(chunks, chunk)
		}
	}
	
	return chunks
}

// ========== ZONE VALIDATION ==========

// ValidateZoneAccess checks if a player can access a zone
func (zm *ZoneManager) ValidateZoneAccess(zone *Zone, playerLevel int, playerClass string, playerQuests []string) error {
	// Check level requirement
	if playerLevel < zone.MinLevel {
		return fmt.Errorf("requires level %d or higher", zone.MinLevel)
	}
	
	if zone.MaxLevel > 0 && playerLevel > zone.MaxLevel {
		return fmt.Errorf("level too high for this zone")
	}
	
	// Check class restrictions
	if len(zone.Restrictions.AllowedClasses) > 0 {
		allowed := false
		for _, allowedClass := range zone.Restrictions.AllowedClasses {
			if allowedClass == playerClass {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("%s class cannot enter this zone", playerClass)
		}
	}
	
	// Check quest requirements
	if zone.Restrictions.RequiredQuest != "" {
		hasQuest := false
		for _, questID := range playerQuests {
			if questID == zone.Restrictions.RequiredQuest {
				hasQuest = true
				break
			}
		}
		if !hasQuest {
			return fmt.Errorf("requires quest %s", zone.Restrictions.RequiredQuest)
		}
	}
	
	return nil
}

// checkZoneRestrictions checks all zone restrictions for a player
func (zm *ZoneManager) checkZoneRestrictions(zone *Zone, playerID string) error {
	// This would fetch player data and validate
	// Simplified for now
	return nil
}

// ========== ZONE STATISTICS ==========

// GetZoneStats returns statistics for a zone
func (zm *ZoneManager) GetZoneStats(zoneID string) (*ZoneStats, error) {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	zone, exists := zm.zones[zoneID]
	if !exists {
		return nil, fmt.Errorf("zone %s not found", zoneID)
	}
	
	stats := &ZoneStats{
		ZoneID:      zoneID,
		PlayerCount: 0,
		LastUpdated: time.Now(),
	}
	
	// Count players in zone instances
	for _, instance := range zm.instances {
		if instance.ZoneID == zoneID && instance.IsActive {
			stats.PlayerCount += instance.PlayerCount
			stats.InstanceCount++
		}
	}
	
	return stats, nil
}

// GetAllZoneStats returns statistics for all zones
func (zm *ZoneManager) GetAllZoneStats() map[string]*ZoneStats {
	zm.mu.RLock()
	defer zm.mu.RUnlock()
	
	stats := make(map[string]*ZoneStats)
	
	for zoneID := range zm.zones {
		zoneStats, _ := zm.GetZoneStats(zoneID)
		stats[zoneID] = zoneStats
	}
	
	return stats
}

// ========== EVENT HANDLING ==========

// emitEvent emits a zone event
func (zm *ZoneManager) emitEvent(event *ZoneEvent) {
	event.ID = generateEventID()
	select {
	case zm.eventBus <- event:
	default:
		// Event bus full, log warning
		fmt.Printf("Zone event bus full, dropping event: %s\n", event.Type)
	}
}

// processEvents processes zone events
func (zm *ZoneManager) processEvents(ctx context.Context) {
	for {
		select {
		case <-zm.stopChan:
			return
		case <-ctx.Done():
			return
		case event := <-zm.eventBus:
			zm.handleEvent(ctx, event)
		}
	}
}

// handleEvent handles a zone event
func (zm *ZoneManager) handleEvent(ctx context.Context, event *ZoneEvent) {
	// Store event in Redis
	eventJSON, _ := json.Marshal(event)
	key := fmt.Sprintf("zone:events:%s:%s", event.ZoneID, event.ID)
	zm.redisClient.Set(ctx, key, eventJSON, 1*time.Hour)
	
	// Publish to zone channel
	zm.redisClient.Publish(ctx, "zone:"+event.ZoneID, eventJSON)
	
	// Handle specific event types
	switch event.Type {
	case "player_enter_zone":
		zm.handlePlayerEnterZone(event)
	case "player_leave_zone":
		zm.handlePlayerLeaveZone(event)
	case "player_teleport":
		zm.handlePlayerTeleport(event)
	}
}

// handlePlayerEnterZone handles player entering a zone
func (zm *ZoneManager) handlePlayerEnterZone(event *ZoneEvent) {
	// Load chunks around player
	if zm.config.EnableChunking {
		chunks := zm.GetSurroundingChunks(event.ZoneID, event.Position)
		for _, chunk := range chunks {
			zm.LoadChunk(context.Background(), chunk)
		}
	}
}

// handlePlayerLeaveZone handles player leaving a zone
func (zm *ZoneManager) handlePlayerLeaveZone(event *ZoneEvent) {
	// Unload chunks if no players nearby
	// Implementation would check other players in chunks
}

// handlePlayerTeleport handles player teleport events
func (zm *ZoneManager) handlePlayerTeleport(event *ZoneEvent) {
	// Log teleport for anti-cheat
	key := fmt.Sprintf("player:teleports:%s", event.PlayerID)
	data, _ := json.Marshal(event)
	zm.redisClient.LPush(context.Background(), key, data)
	zm.redisClient.LTrim(context.Background(), key, 0, 99)
}

// ========== CLEANUP ROUTINES ==========

// cleanupInstances removes expired instances
func (zm *ZoneManager) cleanupInstances(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	
	for {
		select {
		case <-zm.stopChan:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			zm.removeExpiredInstances(ctx)
		}
	}
}

// removeExpiredInstances removes expired zone instances
func (zm *ZoneManager) removeExpiredInstances(ctx context.Context) {
	zm.mu.Lock()
	defer zm.mu.Unlock()
	
	now := time.Now()
	for id, instance := range zm.instances {
		if !instance.IsActive || now.After(instance.ExpiresAt) {
			delete(zm.instances, id)
			zm.deleteInstance(ctx, id)
		}
	}
}

// unloadInactiveChunks unloads chunks that haven't been accessed recently
func (zm *ZoneManager) unloadInactiveChunks(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	
	for {
		select {
		case <-zm.stopChan:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			zm.unloadOldChunks(ctx)
		}
	}
}

// unloadOldChunks unloads chunks not accessed recently
func (zm *ZoneManager) unloadOldChunks(ctx context.Context) {
	if !zm.config.EnableChunking {
		return
	}
	
	// This would iterate through loaded chunks and unload old ones
	// Simplified for now
}

// ========== PERSISTENCE ==========

// saveZone saves a zone to the database
func (zm *ZoneManager) saveZone(ctx context.Context, zone *Zone) error {
	zoneJSON, err := json.Marshal(zone)
	if err != nil {
		return err
	}
	
	key := fmt.Sprintf("zone:%s", zone.ID)
	return zm.redisClient.Set(ctx, key, zoneJSON, 0).Err()
}

// deleteZone deletes a zone from the database
func (zm *ZoneManager) deleteZone(ctx context.Context, zoneID string) error {
	key := fmt.Sprintf("zone:%s", zoneID)
	return zm.redisClient.Del(ctx, key).Err()
}

// loadZones loads all zones from the database
func (zm *ZoneManager) loadZones(ctx context.Context) error {
	pattern := "zone:*"
	keys, err := zm.redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return err
	}
	
	for _, key := range keys {
		zoneJSON, err := zm.redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}
		
		var zone Zone
		if err := json.Unmarshal([]byte(zoneJSON), &zone); err == nil {
			zm.zones[zone.ID] = &zone
		}
	}
	
	// If no zones loaded, create default ones
	if len(zm.zones) == 0 {
		zm.createDefaultZones(ctx)
	}
	
	return nil
}

// saveInstance saves a zone instance to Redis
func (zm *ZoneManager) saveInstance(ctx context.Context, instance *ZoneInstance) error {
	instanceJSON, err := json.Marshal(instance)
	if err != nil {
		return err
	}
	
	key := fmt.Sprintf("zone:instance:%s", instance.ID)
	ttl := time.Until(instance.ExpiresAt)
	return zm.redisClient.Set(ctx, key, instanceJSON, ttl).Err()
}

// deleteInstance deletes a zone instance from Redis
func (zm *ZoneManager) deleteInstance(ctx context.Context, instanceID string) error {
	key := fmt.Sprintf("zone:instance:%s", instanceID)
	return zm.redisClient.Del(ctx, key).Err()
}

// createDefaultZones creates default zones
func (zm *ZoneManager) createDefaultZones(ctx context.Context) {
	defaultZones := []*Zone{
		{
			ID:          "start_zone",
			Name:        "Tutorial Zone",
			Type:        "overworld",
			Description: "A safe zone for new players to learn the game",
			MinLevel:    1,
			MaxLevel:    5,
			Width:       500,
			Height:      500,
			IsPvP:       false,
			IsSafeZone:  true,
			Weather:     "sunny",
			Ambience:    "peaceful",
			SpawnPoints: []Position{{X: 250, Y: 250, Z: 0, ZoneID: "start_zone"}},
		},
		{
			ID:          "pvp_arena",
			Name:        "PvP Arena",
			Type:        "pvp",
			Description: "Player vs player combat arena",
			MinLevel:    10,
			MaxLevel:    0,
			Width:       200,
			Height:      200,
			IsPvP:       true,
			IsSafeZone:  false,
			Weather:     "clear",
			Ambience:    "battle",
			SpawnPoints: []Position{{X: 100, Y: 100, Z: 0, ZoneID: "pvp_arena"}},
		},
	}
	
	for _, zone := range defaultZones {
		zm.CreateZone(ctx, zone)
	}
}

// ========== UTILITY FUNCTIONS ==========

// generateInstanceID generates a unique instance ID
func generateInstanceID() string {
	return fmt.Sprintf("inst_%d_%s", time.Now().UnixNano(), randomString(8))
}

// generateTeleportID generates a unique teleport ID
func generateTeleportID() string {
	return fmt.Sprintf("tp_%d", time.Now().UnixNano())
}

// generateEventID generates a unique event ID
func generateEventID() string {
	return fmt.Sprintf("zevt_%d", time.Now().UnixNano())
}

// randomString generates a random string
func randomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[time.Now().UnixNano()%int64(len(charset))]
	}
	return string(b)
}