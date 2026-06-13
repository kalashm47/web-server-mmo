// internal/services/world/world.go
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

// WorldService manages the game world state, zones, and game loop
type WorldService struct {
	redisClient  *redis.Client
	config       *WorldConfig
	zones        map[string]*Zone
	players      map[string]*WorldPlayer
	npcs         map[string]*NPC
	objects      map[string]*WorldObject
	mu           sync.RWMutex
	gameLoopTick *time.Ticker
	stopChan     chan struct{}
	metrics      *WorldMetrics
}

// WorldConfig holds configuration for the world service
type WorldConfig struct {
	TickRate          int           // Ticks per second (20 = 50ms per tick)
	MaxPlayersPerZone int           // Maximum players in a single zone
	ViewDistance      float64       // How far players can see (units)
	SaveInterval      time.Duration // How often to save world state
	EnablePvP         bool          // Enable player vs player combat
	EnableNPCMovement bool          // Enable NPC movement AI
	EnableDynamicSpawn bool         // Enable dynamic NPC spawning
	MaxNPCsPerZone    int           // Maximum NPCs per zone
	WorldTimeScale    float64       // Speed of day/night cycle (1.0 = real time)
}

// WorldMetrics tracks world performance metrics
type WorldMetrics struct {
	ActiveZones     int            `json:"active_zones"`
	TotalPlayers    int            `json:"total_players"`
	TotalNPCs       int            `json:"total_npcs"`
	TotalObjects    int            `json:"total_objects"`
	MessagesPerTick int64          `json:"messages_per_tick"`
	AverageTickTime time.Duration  `json:"average_tick_time"`
	LastTickTime    time.Time      `json:"last_tick_time"`
	mu              sync.RWMutex
}

// Zone represents a region in the game world
type Zone struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Type        string                 `json:"type"` // town, forest, dungeon, pvp, raid
	MinLevel    int                    `json:"min_level"`
	MaxLevel    int                    `json:"max_level"`
	Width       float64                `json:"width"`
	Height      float64                `json:"height"`
	SpawnPoint  Position               `json:"spawn_point"`
	IsPvP       bool                   `json:"is_pvp"`
	IsSafeZone  bool                   `json:"is_safe_zone"`
	Weather     string                 `json:"weather"` // sunny, rainy, snowy, storm
	TimeOfDay   float64                `json:"time_of_day"` // 0-24 hours
	Metadata    map[string]interface{} `json:"metadata"`
	Players     map[string]*WorldPlayer `json:"-"`
	NPCs        map[string]*NPC        `json:"-"`
	Objects     map[string]*WorldObject `json:"-"`
	mu          sync.RWMutex
}

// WorldPlayer represents a player in the world
type WorldPlayer struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Level      int       `json:"level"`
	Position   Position  `json:"position"`
	Velocity   Velocity  `json:"velocity"`
	HP         int       `json:"hp"`
	MaxHP      int       `json:"max_hp"`
	Mana       int       `json:"mana"`
	MaxMana    int       `json:"max_mana"`
	Status     string    `json:"status"` // idle, moving, combat, casting
	TargetID   string    `json:"target_id"`
	LastUpdate time.Time `json:"last_update"`
	IsMoving   bool      `json:"is_moving"`
	Speed      float64   `json:"speed"`
}

// NPC represents a non-player character in the world
type NPC struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type"` // monster, vendor, quest_giver, guard
	Level      int                    `json:"level"`
	Position   Position               `json:"position"`
	HP         int                    `json:"hp"`
	MaxHP      int                    `json:"max_hp"`
	Aggressive bool                   `json:"aggressive"`
	AggroRange float64                `json:"aggro_range"`
	AttackRange float64               `json:"attack_range"`
	Speed      float64                `json:"speed"`
	RespawnTime time.Duration         `json:"respawn_time"`
	RespawnAt   time.Time             `json:"respawn_at"`
	IsAlive     bool                  `json:"is_alive"`
	MovementAI  string                `json:"movement_ai"` // idle, patrol, wander, follow
	PatrolPath  []Position            `json:"patrol_path"`
	CurrentPath int                   `json:"current_path"`
	Dialog      map[string]string     `json:"dialog"`
	Metadata    map[string]interface{} `json:"metadata"`
}

// WorldObject represents a static or interactive object in the world
type WorldObject struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type"` // chest, door, portal, resource
	Position   Position               `json:"position"`
	IsInteractable bool               `json:"is_interactable"`
	IsSolid    bool                   `json:"is_solid"`
	State      string                 `json:"state"` // open, closed, collected, active
	RespawnTime time.Duration         `json:"respawn_time"`
	RespawnAt   time.Time             `json:"respawn_at"`
	Metadata    map[string]interface{} `json:"metadata"`
}

// Position represents a location in the world
type Position struct {
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Z         float64   `json:"z"`
	ZoneID    string    `json:"zone_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Velocity represents movement speed and direction
type Velocity struct {
	DX        float64   `json:"dx"`
	DY        float64   `json:"dy"`
	DZ        float64   `json:"dz"`
	Speed     float64   `json:"speed"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WorldEvent represents an event in the game world
type WorldEvent struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"` // player_enter, player_leave, player_move, combat, interact
	ZoneID    string                 `json:"zone_id"`
	SourceID  string                 `json:"source_id"`
	TargetID  string                 `json:"target_id,omitempty"`
	Data      map[string]interface{} `json:"data"`
	Timestamp time.Time              `json:"timestamp"`
}

// DefaultWorldConfig returns default world configuration
func DefaultWorldConfig() *WorldConfig {
	return &WorldConfig{
		TickRate:          20,
		MaxPlayersPerZone: 100,
		ViewDistance:      50.0,
		SaveInterval:      5 * time.Minute,
		EnablePvP:         true,
		EnableNPCMovement: true,
		EnableDynamicSpawn: true,
		MaxNPCsPerZone:    200,
		WorldTimeScale:    1.0,
	}
}

// NewWorldService creates a new world service instance
func NewWorldService(redisClient *redis.Client, config *WorldConfig) *WorldService {
	if config == nil {
		config = DefaultWorldConfig()
	}
	
	return &WorldService{
		redisClient: redisClient,
		config:      config,
		zones:       make(map[string]*Zone),
		players:     make(map[string]*WorldPlayer),
		npcs:        make(map[string]*NPC),
		objects:     make(map[string]*WorldObject),
		stopChan:    make(chan struct{}),
		metrics:     &WorldMetrics{},
	}
}

// Start starts the world service game loop
func (ws *WorldService) Start(ctx context.Context) error {
	// Initialize zones
	if err := ws.loadZones(ctx); err != nil {
		return fmt.Errorf("failed to load zones: %w", err)
	}
	
	// Start game loop
	tickInterval := time.Second / time.Duration(ws.config.TickRate)
	ws.gameLoopTick = time.NewTicker(tickInterval)
	
	go ws.gameLoop(ctx)
	go ws.worldSaveLoop(ctx)
	go ws.eventProcessor(ctx)
	
	return nil
}

// Stop stops the world service
func (ws *WorldService) Stop() {
	close(ws.stopChan)
	if ws.gameLoopTick != nil {
		ws.gameLoopTick.Stop()
	}
}

// gameLoop is the main game loop that processes world updates
func (ws *WorldService) gameLoop(ctx context.Context) {
	lastTime := time.Now()
	tickCount := 0
	
	for {
		select {
		case <-ws.stopChan:
			return
		case <-ctx.Done():
			return
		case t := <-ws.gameLoopTick.C:
			startTime := time.Now()
			
			// Process world updates
			ws.updateWorld(ctx)
			ws.processMovements(ctx)
			ws.processCombat(ctx)
			ws.processNPCs(ctx)
			ws.processSpawners(ctx)
			
			// Calculate metrics
			tickDuration := time.Since(startTime)
			ws.metrics.mu.Lock()
			ws.metrics.AverageTickTime = (ws.metrics.AverageTickTime + tickDuration) / 2
			ws.metrics.LastTickTime = t
			tickCount++
			if tickCount%100 == 0 {
				ws.metrics.MessagesPerTick = ws.calculateMessagesPerTick()
			}
			ws.metrics.mu.Unlock()
			
			// Log slow ticks
			if tickDuration > 50*time.Millisecond {
				fmt.Printf("Slow tick: %v\n", tickDuration)
			}
			
			lastTime = t
		}
	}
}

// updateWorld updates the global world state
func (ws *WorldService) updateWorld(ctx context.Context) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	// Update world time
	for _, zone := range ws.zones {
		zone.mu.Lock()
		zone.TimeOfDay += 0.1 * ws.config.WorldTimeScale
		if zone.TimeOfDay >= 24 {
			zone.TimeOfDay -= 24
		}
		
		// Update weather based on time
		ws.updateWeather(zone)
		zone.mu.Unlock()
	}
	
	// Update zone metrics
	ws.metrics.mu.Lock()
	ws.metrics.ActiveZones = len(ws.zones)
	ws.metrics.TotalPlayers = len(ws.players)
	ws.metrics.TotalNPCs = len(ws.npcs)
	ws.metrics.TotalObjects = len(ws.objects)
	ws.metrics.mu.Unlock()
}

// processMovements processes player and NPC movements
func (ws *WorldService) processMovements(ctx context.Context) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	// Process player movements
	for _, player := range ws.players {
		if player.IsMoving {
			ws.updatePlayerPosition(player)
		}
		
		// Check for zone boundaries
		zone := ws.zones[player.Position.ZoneID]
		if zone != nil {
			ws.checkZoneBoundaries(player, zone)
		}
	}
	
	// Process NPC movements
	if ws.config.EnableNPCMovement {
		for _, npc := range ws.npcs {
			if npc.IsAlive {
				ws.updateNPCPosition(npc)
			}
		}
	}
}

// processCombat processes combat in the world
func (ws *WorldService) processCombat(ctx context.Context) {
	if !ws.config.EnablePvP {
		return
	}
	
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	for _, zone := range ws.zones {
		if !zone.IsPvP && !zone.IsSafeZone {
			continue
		}
		
		zone.mu.RLock()
		// Process player vs player combat
		for _, player := range zone.Players {
			if player.Status == "combat" && player.TargetID != "" {
				target, exists := zone.Players[player.TargetID]
				if exists && ws.isInRange(player.Position, target.Position, player.AttackRange) {
					ws.initiateCombat(ctx, player, target)
				}
			}
		}
		zone.mu.RUnlock()
	}
}

// processNPCs processes NPC AI and behavior
func (ws *WorldService) processNPCs(ctx context.Context) {
	if !ws.config.EnableNPCMovement {
		return
	}
	
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	for _, npc := range ws.npcs {
		if !npc.IsAlive {
			continue
		}
		
		switch npc.MovementAI {
		case "idle":
			// Do nothing
		case "wander":
			ws.processWanderAI(npc)
		case "patrol":
			ws.processPatrolAI(npc)
		case "follow":
			ws.processFollowAI(npc)
		}
		
		// Check for aggressive behavior
		if npc.Aggressive {
			ws.checkAggro(npc)
		}
	}
}

// processSpawners processes NPC and object respawning
func (ws *WorldService) processSpawners(ctx context.Context) {
	if !ws.config.EnableDynamicSpawn {
		return
	}
	
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	now := time.Now()
	
	// Respawn NPCs
	for _, npc := range ws.npcs {
		if !npc.IsAlive && now.After(npc.RespawnAt) {
			ws.respawnNPC(npc)
		}
	}
	
	// Respawn objects
	for _, obj := range ws.objects {
		if obj.State == "collected" && now.After(obj.RespawnAt) {
			ws.respawnObject(obj)
		}
	}
}

// AddPlayer adds a player to the world
func (ws *WorldService) AddPlayer(ctx context.Context, playerID, playerName string, level int, spawnPosition Position) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	// Check if player already exists
	if _, exists := ws.players[playerID]; exists {
		return fmt.Errorf("player %s already in world", playerID)
	}
	
	// Create world player
	worldPlayer := &WorldPlayer{
		ID:         playerID,
		Name:       playerName,
		Level:      level,
		Position:   spawnPosition,
		Velocity:   Velocity{},
		HP:         100,
		MaxHP:      100,
		Mana:       50,
		MaxMana:    50,
		Status:     "idle",
		LastUpdate: time.Now(),
		IsMoving:   false,
		Speed:      5.0,
	}
	
	// Add to zone
	zone, exists := ws.zones[spawnPosition.ZoneID]
	if !exists {
		return fmt.Errorf("zone %s not found", spawnPosition.ZoneID)
	}
	
	zone.mu.Lock()
	if len(zone.Players) >= ws.config.MaxPlayersPerZone {
		zone.mu.Unlock()
		return fmt.Errorf("zone %s is full", zone.Name)
	}
	zone.Players[playerID] = worldPlayer
	zone.mu.Unlock()
	
	ws.players[playerID] = worldPlayer
	
	// Broadcast player join event
	ws.broadcastToZone(ctx, spawnPosition.ZoneID, "player_join", map[string]interface{}{
		"player_id":   playerID,
		"player_name": playerName,
		"position":    spawnPosition,
	})
	
	// Store in Redis
	ws.storePlayerInRedis(ctx, worldPlayer)
	
	return nil
}

// RemovePlayer removes a player from the world
func (ws *WorldService) RemovePlayer(ctx context.Context, playerID string) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	player, exists := ws.players[playerID]
	if !exists {
		return fmt.Errorf("player %s not found", playerID)
	}
	
	// Remove from zone
	zone := ws.zones[player.Position.ZoneID]
	if zone != nil {
		zone.mu.Lock()
		delete(zone.Players, playerID)
		zone.mu.Unlock()
	}
	
	delete(ws.players, playerID)
	
	// Broadcast player leave event
	ws.broadcastToZone(ctx, player.Position.ZoneID, "player_leave", map[string]interface{}{
		"player_id": playerID,
	})
	
	// Remove from Redis
	ws.removePlayerFromRedis(ctx, playerID)
	
	return nil
}

// UpdatePlayerPosition updates a player's position
func (ws *WorldService) UpdatePlayerPosition(ctx context.Context, playerID string, newPosition Position) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	player, exists := ws.players[playerID]
	if !exists {
		return fmt.Errorf("player %s not found", playerID)
	}
	
	oldZoneID := player.Position.ZoneID
	newZoneID := newPosition.ZoneID
	
	// Update position
	player.Position = newPosition
	player.Position.UpdatedAt = time.Now()
	player.LastUpdate = time.Now()
	
	// Handle zone transition
	if oldZoneID != newZoneID {
		// Remove from old zone
		if oldZone := ws.zones[oldZoneID]; oldZone != nil {
			oldZone.mu.Lock()
			delete(oldZone.Players, playerID)
			oldZone.mu.Unlock()
		}
		
		// Add to new zone
		if newZone := ws.zones[newZoneID]; newZone != nil {
			newZone.mu.Lock()
			newZone.Players[playerID] = player
			newZone.mu.Unlock()
		}
		
		// Broadcast zone transition
		ws.broadcastToZone(ctx, oldZoneID, "player_leave", map[string]interface{}{
			"player_id": playerID,
		})
		ws.broadcastToZone(ctx, newZoneID, "player_join", map[string]interface{}{
			"player_id":   playerID,
			"player_name": player.Name,
			"position":    newPosition,
		})
	}
	
	// Broadcast movement to nearby players
	ws.broadcastMovement(ctx, player, oldZoneID)
	
	// Store in Redis
	ws.storePlayerInRedis(ctx, player)
	
	return nil
}

// GetPlayersInRange returns players within view distance of a position
func (ws *WorldService) GetPlayersInRange(zoneID string, position Position, radius float64) []*WorldPlayer {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	zone, exists := ws.zones[zoneID]
	if !exists {
		return []*WorldPlayer{}
	}
	
	zone.mu.RLock()
	defer zone.mu.RUnlock()
	
	var nearby []*WorldPlayer
	
	for _, player := range zone.Players {
		distance := ws.calculateDistance(position, player.Position)
		if distance <= radius {
			nearby = append(nearby, player)
		}
	}
	
	return nearby
}

// CreateZone creates a new zone in the world
func (ws *WorldService) CreateZone(ctx context.Context, zone *Zone) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	if _, exists := ws.zones[zone.ID]; exists {
		return fmt.Errorf("zone %s already exists", zone.ID)
	}
	
	zone.Players = make(map[string]*WorldPlayer)
	zone.NPCs = make(map[string]*NPC)
	zone.Objects = make(map[string]*WorldObject)
	
	ws.zones[zone.ID] = zone
	
	// Store in Redis
	return ws.storeZoneInRedis(ctx, zone)
}

// GetZone returns a zone by ID
func (ws *WorldService) GetZone(zoneID string) (*Zone, error) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	zone, exists := ws.zones[zoneID]
	if !exists {
		return nil, fmt.Errorf("zone %s not found", zoneID)
	}
	
	return zone, nil
}

// SpawnNPC spawns an NPC in a zone
func (ws *WorldService) SpawnNPC(ctx context.Context, zoneID string, npc *NPC) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	zone, exists := ws.zones[zoneID]
	if !exists {
		return fmt.Errorf("zone %s not found", zoneID)
	}
	
	zone.mu.Lock()
	defer zone.mu.Unlock()
	
	if len(zone.NPCs) >= ws.config.MaxNPCsPerZone {
		return fmt.Errorf("zone %s has reached maximum NPCs", zoneID)
	}
	
	npc.IsAlive = true
	zone.NPCs[npc.ID] = npc
	ws.npcs[npc.ID] = npc
	
	// Store in Redis
	ws.storeNPCInRedis(ctx, npc)
	
	return nil
}

// SpawnObject spawns a world object in a zone
func (ws *WorldService) SpawnObject(ctx context.Context, zoneID string, obj *WorldObject) error {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	
	zone, exists := ws.zones[zoneID]
	if !exists {
		return fmt.Errorf("zone %s not found", zoneID)
	}
	
	zone.mu.Lock()
	defer zone.mu.Unlock()
	
	zone.Objects[obj.ID] = obj
	ws.objects[obj.ID] = obj
	
	// Store in Redis
	ws.storeObjectInRedis(ctx, obj)
	
	return nil
}

// ========== PRIVATE METHODS ==========

// loadZones loads all zones from storage
func (ws *WorldService) loadZones(ctx context.Context) error {
	// Load from Redis or database
	// This would typically load from a database
	
	// Create default zones for now
	defaultZones := ws.createDefaultZones()
	for _, zone := range defaultZones {
		ws.zones[zone.ID] = zone
	}
	
	return nil
}

// createDefaultZones creates default zones for testing
func (ws *WorldService) createDefaultZones() []*Zone {
	return []*Zone{
		{
			ID:         "start_zone",
			Name:       "Starting Zone",
			Type:       "town",
			MinLevel:   1,
			MaxLevel:   10,
			Width:      1000,
			Height:     1000,
			SpawnPoint: Position{X: 500, Y: 500, Z: 0, ZoneID: "start_zone"},
			IsPvP:      false,
			IsSafeZone: true,
			Weather:    "sunny",
			TimeOfDay:  12,
			Players:    make(map[string]*WorldPlayer),
			NPCs:       make(map[string]*NPC),
			Objects:    make(map[string]*WorldObject),
		},
		{
			ID:         "forest",
			Name:       "Enchanted Forest",
			Type:       "forest",
			MinLevel:   5,
			MaxLevel:   20,
			Width:      2000,
			Height:     2000,
			SpawnPoint: Position{X: 1000, Y: 1000, Z: 0, ZoneID: "forest"},
			IsPvP:      true,
			IsSafeZone: false,
			Weather:    "rainy",
			TimeOfDay:  14,
			Players:    make(map[string]*WorldPlayer),
			NPCs:       make(map[string]*NPC),
			Objects:    make(map[string]*WorldObject),
		},
	}
}

// updateWeather updates zone weather based on time and conditions
func (ws *WorldService) updateWeather(zone *Zone) {
	// Simple weather system
	if zone.TimeOfDay < 6 || zone.TimeOfDay > 20 {
		if zone.Weather != "night" {
			zone.Weather = "night"
		}
	} else {
		if zone.Weather == "night" {
			zone.Weather = "sunny"
		}
	}
}

// updatePlayerPosition updates a player's position based on velocity
func (ws *WorldService) updatePlayerPosition(player *WorldPlayer) {
	now := time.Now()
	deltaTime := now.Sub(player.LastUpdate).Seconds()
	
	if deltaTime > 0.1 {
		deltaTime = 0.1 // Cap delta time
	}
	
	// Update position based on velocity
	player.Position.X += player.Velocity.DX * deltaTime
	player.Position.Y += player.Velocity.DY * deltaTime
	player.Position.Z += player.Velocity.DZ * deltaTime
	player.Position.UpdatedAt = now
	player.LastUpdate = now
}

// checkZoneBoundaries checks if player has left zone boundaries
func (ws *WorldService) checkZoneBoundaries(player *WorldPlayer, zone *Zone) {
	// Check boundaries
	if player.Position.X < 0 {
		player.Position.X = 0
	} else if player.Position.X > zone.Width {
		player.Position.X = zone.Width
	}
	
	if player.Position.Y < 0 {
		player.Position.Y = 0
	} else if player.Position.Y > zone.Height {
		player.Position.Y = zone.Height
	}
}

// updateNPCPosition updates an NPC's position based on AI
func (ws *WorldService) updateNPCPosition(npc *NPC) {
	// This would implement NPC movement logic
	// Simplified for now
}

// processWanderAI implements wandering behavior for NPCs
func (ws *WorldService) processWanderAI(npc *NPC) {
	// Random wandering logic
	// Simplified - would be more complex in production
}

// processPatrolAI implements patrol behavior for NPCs
func (ws *WorldService) processPatrolAI(npc *NPC) {
	if len(npc.PatrolPath) == 0 {
		return
	}
	
	// Move to next patrol point
	target := npc.PatrolPath[npc.CurrentPath]
	distance := ws.calculateDistance(npc.Position, target)
	
	if distance < 5.0 {
		// Reached waypoint, move to next
		npc.CurrentPath = (npc.CurrentPath + 1) % len(npc.PatrolPath)
	} else {
		// Move towards waypoint
		dx := target.X - npc.Position.X
		dy := target.Y - npc.Position.Y
		dz := target.Z - npc.Position.Z
		
		norm := math.Sqrt(dx*dx + dy*dy + dz*dz)
		if norm > 0 {
			npc.Position.X += (dx / norm) * npc.Speed * 0.1
			npc.Position.Y += (dy / norm) * npc.Speed * 0.1
			npc.Position.Z += (dz / norm) * npc.Speed * 0.1
		}
	}
}

// processFollowAI implements following behavior for NPCs
func (ws *WorldService) processFollowAI(npc *NPC) {
	// Follow target logic
	// Simplified for now
}

// checkAggro checks if NPC should aggro on nearby players
func (ws *WorldService) checkAggro(npc *NPC) {
	zone := ws.zones[npc.Position.ZoneID]
	if zone == nil {
		return
	}
	
	zone.mu.RLock()
	defer zone.mu.RUnlock()
	
	for _, player := range zone.Players {
		distance := ws.calculateDistance(npc.Position, player.Position)
		if distance <= npc.AggroRange {
			// NPC aggros on player
			npc.TargetID = player.ID
			// Start combat logic
			break
		}
	}
}

// respawnNPC respawns a dead NPC
func (ws *WorldService) respawnNPC(npc *NPC) {
	npc.IsAlive = true
	npc.HP = npc.MaxHP
	npc.Position = npc.Position // Respawn at spawn point
}

// respawnObject respawns a collected object
func (ws *WorldService) respawnObject(obj *WorldObject) {
	obj.State = "active"
}

// broadcastToZone broadcasts an event to all players in a zone
func (ws *WorldService) broadcastToZone(ctx context.Context, zoneID string, eventType string, data map[string]interface{}) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	zone, exists := ws.zones[zoneID]
	if !exists {
		return
	}
	
	event := WorldEvent{
		ID:        generateEventID(),
		Type:      eventType,
		ZoneID:    zoneID,
		Data:      data,
		Timestamp: time.Now(),
	}
	
	eventJSON, _ := json.Marshal(event)
	
	// Publish to zone channel
	ws.redisClient.Publish(ctx, "world:zone:"+zoneID, eventJSON)
}

// broadcastMovement broadcasts player movement to nearby players
func (ws *WorldService) broadcastMovement(ctx context.Context, player *WorldPlayer, zoneID string) {
	nearby := ws.GetPlayersInRange(zoneID, player.Position, ws.config.ViewDistance)
	
	movementData := map[string]interface{}{
		"player_id": player.ID,
		"name":      player.Name,
		"position":  player.Position,
		"velocity":  player.Velocity,
	}
	
	for _, nearbyPlayer := range nearby {
		if nearbyPlayer.ID != player.ID {
			ws.sendToPlayer(ctx, nearbyPlayer.ID, "player_moved", movementData)
		}
	}
}

// sendToPlayer sends a message to a specific player
func (ws *WorldService) sendToPlayer(ctx context.Context, playerID string, messageType string, data map[string]interface{}) {
	message := map[string]interface{}{
		"type":      messageType,
		"data":      data,
		"timestamp": time.Now().Unix(),
	}
	
	messageJSON, _ := json.Marshal(message)
	ws.redisClient.Publish(ctx, "player:"+playerID, messageJSON)
}

// initiateCombat initiates combat between two players
func (ws *WorldService) initiateCombat(ctx context.Context, attacker, defender *WorldPlayer) {
	combatEvent := map[string]interface{}{
		"type":       "combat_start",
		"attacker_id": attacker.ID,
		"defender_id": defender.ID,
		"position":   attacker.Position,
	}
	
	ws.broadcastToZone(ctx, attacker.Position.ZoneID, "combat", combatEvent)
}

// isInRange checks if two positions are within a range
func (ws *WorldService) isInRange(pos1, pos2 Position, rangeVal float64) bool {
	return ws.calculateDistance(pos1, pos2) <= rangeVal
}

// calculateDistance calculates Euclidean distance between two positions
func (ws *WorldService) calculateDistance(pos1, pos2 Position) float64 {
	dx := pos1.X - pos2.X
	dy := pos1.Y - pos2.Y
	dz := pos1.Z - pos2.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

// calculateMessagesPerTick calculates average messages per tick
func (ws *WorldService) calculateMessagesPerTick() int64 {
	// Implementation would track message counts
	return 0
}

// worldSaveLoop periodically saves world state
func (ws *WorldService) worldSaveLoop(ctx context.Context) {
	ticker := time.NewTicker(ws.config.SaveInterval)
	defer ticker.Stop()
	
	for {
		select {
		case <-ws.stopChan:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			ws.saveWorldState(ctx)
		}
	}
}

// saveWorldState saves the current world state
func (ws *WorldService) saveWorldState(ctx context.Context) {
	ws.mu.RLock()
	defer ws.mu.RUnlock()
	
	// Save zone states
	for _, zone := range ws.zones {
		ws.storeZoneInRedis(ctx, zone)
	}
	
	// Save NPC states
	for _, npc := range ws.npcs {
		ws.storeNPCInRedis(ctx, npc)
	}
	
	// Save object states
	for _, obj := range ws.objects {
		ws.storeObjectInRedis(ctx, obj)
	}
}

// eventProcessor processes world events
func (ws *WorldService) eventProcessor(ctx context.Context) {
	// Subscribe to world events
	pubsub := ws.redisClient.Subscribe(ctx, "world:events")
	defer pubsub.Close()
	
	for {
		select {
		case <-ws.stopChan:
			return
		case <-ctx.Done():
			return
		case msg := <-pubsub.Channel():
			var event WorldEvent
			if err := json.Unmarshal([]byte(msg.Payload), &event); err == nil {
				ws.processEvent(ctx, &event)
			}
		}
	}
}

// processEvent processes a world event
func (ws *WorldService) processEvent(ctx context.Context, event *WorldEvent) {
	switch event.Type {
	case "player_move":
		// Handle player movement event
	case "player_attack":
		// Handle player attack event
	case "player_interact":
		// Handle player interaction
	default:
		// Unknown event type
	}
}

// ========== REDIS STORAGE ==========

func (ws *WorldService) storePlayerInRedis(ctx context.Context, player *WorldPlayer) {
	key := fmt.Sprintf("world:player:%s", player.ID)
	data, _ := json.Marshal(player)
	ws.redisClient.Set(ctx, key, data, 5*time.Minute)
}

func (ws *WorldService) removePlayerFromRedis(ctx context.Context, playerID string) {
	key := fmt.Sprintf("world:player:%s", playerID)
	ws.redisClient.Del(ctx, key)
}

func (ws *WorldService) storeZoneInRedis(ctx context.Context, zone *Zone) {
	key := fmt.Sprintf("world:zone:%s", zone.ID)
	data, _ := json.Marshal(zone)
	ws.redisClient.Set(ctx, key, data, 0)
}

func (ws *WorldService) storeNPCInRedis(ctx context.Context, npc *NPC) {
	key := fmt.Sprintf("world:npc:%s", npc.ID)
	data, _ := json.Marshal(npc)
	ws.redisClient.Set(ctx, key, data, 0)
}

func (ws *WorldService) storeObjectInRedis(ctx context.Context, obj *WorldObject) {
	key := fmt.Sprintf("world:object:%s", obj.ID)
	data, _ := json.Marshal(obj)
	ws.redisClient.Set(ctx, key, data, 0)
}

// generateEventID generates a unique event ID
func generateEventID() string {
	return fmt.Sprintf("evt_%d", time.Now().UnixNano())
}