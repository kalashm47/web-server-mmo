// internal/services/player/player.go
package player

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// PlayerService handles all player-related operations
type PlayerService struct {
	db          *pgxpool.Pool
	redisClient *redis.Client
	cache       *PlayerCache
	config      *PlayerConfig
	mu          sync.RWMutex
}

// PlayerConfig holds configuration for the player service
type PlayerConfig struct {
	MaxPlayers        int           // Maximum players allowed on server
	StartingLevel     int           // Default level for new players
	StartingGold      int           // Default gold for new players
	StartingPosition  Position      // Default spawn position
	MaxInventorySize  int           // Maximum inventory slots
	SaveInterval      time.Duration // How often to save player data
	CacheTTL          time.Duration // Cache TTL for player data
	EnableGuilds      bool          // Enable guild system
	EnableParties     bool          // Enable party system
}

// Player represents a game player
type Player struct {
	ID            string                 `json:"id"`
	UserID        string                 `json:"user_id"`
	Username      string                 `json:"username"`
	Email         string                 `json:"email"`
	Level         int                    `json:"level"`
	Experience    int                    `json:"experience"`
	ExperienceNext int                   `json:"experience_next"`
	Gold          int                    `json:"gold"`
	Gems          int                    `json:"gems"`
	HP            int                    `json:"hp"`
	MaxHP         int                    `json:"max_hp"`
	Mana          int                    `json:"mana"`
	MaxMana       int                    `json:"max_mana"`
	Stats         PlayerStats            `json:"stats"`
	Position      Position               `json:"position"`
	Equipment     map[string]*EquipmentItem `json:"equipment"`
	Inventory     []*InventoryItem       `json:"inventory"`
	Skills        []*Skill               `json:"skills"`
	Quests        []*Quest               `json:"quests"`
	Achievements  []*Achievement         `json:"achievements"`
	GuildID       string                 `json:"guild_id,omitempty"`
	GuildRole     string                 `json:"guild_role,omitempty"`
	PartyID       string                 `json:"party_id,omitempty"`
	Title         string                 `json:"title"`
	TitleColor    string                 `json:"title_color"`
	Status        string                 `json:"status"` // online, offline, away, busy
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
	LastLogin     time.Time              `json:"last_login"`
	LastLogout    time.Time              `json:"last_logout"`
	PlayTime      int64                  `json:"play_time"` // Total play time in seconds
	IsBanned      bool                   `json:"is_banned"`
	IsDeleted     bool                   `json:"is_deleted"`
	Metadata      map[string]interface{} `json:"metadata"`
}

// PlayerStats represents player attributes
type PlayerStats struct {
	Strength     int `json:"strength"`      // Physical attack power
	Agility      int `json:"agility"`       // Attack speed, critical chance
	Intelligence int `json:"intelligence"`  // Magic attack power
	Vitality     int `json:"vitality"`      // Health pool
	Wisdom       int `json:"wisdom"`        // Mana pool, magic defense
	Defense      int `json:"defense"`       // Physical damage reduction
	MagicResist  int `json:"magic_resist"`  // Magic damage reduction
	Luck         int `json:"luck"`          // Drop rate, critical chance
}

// Position represents a location in the game world
type Position struct {
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Z         float64   `json:"z"`
	ZoneID    string    `json:"zone_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// InventoryItem represents an item in player's inventory
type InventoryItem struct {
	ID          string    `json:"id"`
	ItemID      string    `json:"item_id"`
	Name        string    `json:"name"`
	Quantity    int       `json:"quantity"`
	Slot        int       `json:"slot"`
	Equipped    bool      `json:"equipped"`
	AcquiredAt  time.Time `json:"acquired_at"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
	Metadata    map[string]interface{} `json:"metadata"`
}

// EquipmentItem represents an equipped item
type EquipmentItem struct {
	ItemID      string                 `json:"item_id"`
	Name        string                 `json:"name"`
	Slot        string                 `json:"slot"` // head, chest, legs, feet, weapon, offhand, necklace, ring1, ring2
	Stats       map[string]int         `json:"stats"`
	Enhancement int                    `json:"enhancement"`
	Quality     string                 `json:"quality"` // common, rare, epic, legendary
	Metadata    map[string]interface{} `json:"metadata"`
}

// Skill represents a player skill/spell
type Skill struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Level       int       `json:"level"`
	MaxLevel    int       `json:"max_level"`
	Experience  int       `json:"experience"`
	UnlockedAt  time.Time `json:"unlocked_at"`
	Cooldown    int       `json:"cooldown"` // in milliseconds
	ManaCost    int       `json:"mana_cost"`
	Damage      int       `json:"damage"`
	Description string    `json:"description"`
}

// Quest represents a player quest
type Quest struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"` // active, completed, failed
	Progress    int       `json:"progress"`
	Required    int       `json:"required"`
	RewardGold  int       `json:"reward_gold"`
	RewardExp   int       `json:"reward_exp"`
	RewardItems []string  `json:"reward_items"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
}

// Achievement represents a player achievement
type Achievement struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Points      int       `json:"points"`
	UnlockedAt  time.Time `json:"unlocked_at"`
	Progress    int       `json:"progress"`
	Required    int       `json:"required"`
}

// CreatePlayerRequest represents request to create a new player
type CreatePlayerRequest struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Class    string `json:"class"`
}

// UpdatePlayerRequest represents request to update player data
type UpdatePlayerRequest struct {
	Username    string                 `json:"username,omitempty"`
	Title       string                 `json:"title,omitempty"`
	TitleColor  string                 `json:"title_color,omitempty"`
	Status      string                 `json:"status,omitempty"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// DefaultPlayerConfig returns default player service configuration
func DefaultPlayerConfig() *PlayerConfig {
	return &PlayerConfig{
		MaxPlayers:       5000,
		StartingLevel:    1,
		StartingGold:     100,
		StartingPosition: Position{X: 0, Y: 0, Z: 0, ZoneID: "start_zone"},
		MaxInventorySize: 50,
		SaveInterval:     5 * time.Minute,
		CacheTTL:         1 * time.Hour,
		EnableGuilds:     true,
		EnableParties:    true,
	}
}

// NewPlayerService creates a new player service instance
func NewPlayerService(db *pgxpool.Pool, redisClient *redis.Client, config *PlayerConfig) *PlayerService {
	if config == nil {
		config = DefaultPlayerConfig()
	}
	
	cacheConfig := &CacheConfig{
		RedisTTL:         config.CacheTTL,
		EnableLocalCache: true,
		LocalTTL:         5 * time.Minute,
	}
	
	return &PlayerService{
		db:          db,
		redisClient: redisClient,
		cache:       NewPlayerCache(redisClient, cacheConfig),
		config:      config,
	}
}

// CreatePlayer creates a new player character
func (ps *PlayerService) CreatePlayer(ctx context.Context, req *CreatePlayerRequest) (*Player, error) {
	// Validate request
	if req.UserID == "" {
		return nil, errors.New("user_id is required")
	}
	if req.Username == "" {
		return nil, errors.New("username is required")
	}
	
	// Check if player already exists
	existing, _ := ps.GetPlayerByUserID(ctx, req.UserID)
	if existing != nil {
		return nil, errors.New("player already exists for this user")
	}
	
	// Check if username is taken
	usernameTaken, err := ps.IsUsernameTaken(ctx, req.Username)
	if err != nil {
		return nil, err
	}
	if usernameTaken {
		return nil, errors.New("username is already taken")
	}
	
	// Calculate starting stats based on class
	stats := ps.getStartingStats(req.Class)
	
	// Create player object
	now := time.Now()
	player := &Player{
		ID:             generatePlayerID(),
		UserID:         req.UserID,
		Username:       req.Username,
		Email:          req.Email,
		Level:          ps.config.StartingLevel,
		Experience:     0,
		ExperienceNext: ps.calculateExperienceNeeded(ps.config.StartingLevel),
		Gold:           ps.config.StartingGold,
		Gems:           0,
		HP:             100 + stats.Vitality*10,
		MaxHP:          100 + stats.Vitality*10,
		Mana:           50 + stats.Wisdom*5,
		MaxMana:        50 + stats.Wisdom*5,
		Stats:          stats,
		Position:       ps.config.StartingPosition,
		Equipment:      make(map[string]*EquipmentItem),
		Inventory:      make([]*InventoryItem, 0),
		Skills:         ps.getStartingSkills(req.Class),
		Quests:         make([]*Quest, 0),
		Achievements:   make([]*Achievement, 0),
		Status:         "offline",
		CreatedAt:      now,
		UpdatedAt:      now,
		LastLogin:      now,
		Metadata:       make(map[string]interface{}),
	}
	
	// Insert into database
	err = ps.insertPlayer(ctx, player)
	if err != nil {
		return nil, fmt.Errorf("failed to create player: %w", err)
	}
	
	// Cache the player
	ps.cache.Set(ctx, player)
	
	// Add starting items
	ps.addStartingItems(ctx, player)
	
	// Publish player created event
	ps.publishPlayerEvent(ctx, "player_created", player)
	
	return player, nil
}

// GetPlayer retrieves a player by ID
func (ps *PlayerService) GetPlayer(ctx context.Context, playerID string) (*Player, error) {
	// Try cache first
	player, err := ps.cache.Get(ctx, playerID)
	if err == nil && player != nil {
		return player, nil
	}
	
	// Query from database
	player, err = ps.queryPlayer(ctx, playerID)
	if err != nil {
		return nil, err
	}
	
	// Store in cache
	ps.cache.Set(ctx, player)
	
	return player, nil
}

// GetPlayerByUserID retrieves a player by user ID
func (ps *PlayerService) GetPlayerByUserID(ctx context.Context, userID string) (*Player, error) {
	query := `SELECT id, user_id, username, email, level, experience, gold, gems, 
	          hp, max_hp, mana, max_mana, strength, agility, intelligence, vitality, 
	          wisdom, defense, magic_resist, luck, position_x, position_y, position_z, 
	          zone_id, guild_id, guild_role, title, title_color, status, created_at, 
	          updated_at, last_login, last_logout, play_time, is_banned, metadata
	          FROM players WHERE user_id = $1 AND is_deleted = false`
	
	var player Player
	var posX, posY, posZ float64
	var zoneID string
	
	err := ps.db.QueryRow(ctx, query, userID).Scan(
		&player.ID, &player.UserID, &player.Username, &player.Email,
		&player.Level, &player.Experience, &player.Gold, &player.Gems,
		&player.HP, &player.MaxHP, &player.Mana, &player.MaxMana,
		&player.Stats.Strength, &player.Stats.Agility, &player.Stats.Intelligence,
		&player.Stats.Vitality, &player.Stats.Wisdom, &player.Stats.Defense,
		&player.Stats.MagicResist, &player.Stats.Luck,
		&posX, &posY, &posZ, &zoneID,
		&player.GuildID, &player.GuildRole, &player.Title, &player.TitleColor,
		&player.Status, &player.CreatedAt, &player.UpdatedAt,
		&player.LastLogin, &player.LastLogout, &player.PlayTime,
		&player.IsBanned, &player.Metadata,
	)
	
	if err != nil {
		return nil, fmt.Errorf("player not found: %w", err)
	}
	
	player.Position = Position{
		X:      posX,
		Y:      posY,
		Z:      posZ,
		ZoneID: zoneID,
	}
	
	// Load inventory, skills, etc.
	player.Inventory, _ = ps.loadInventory(ctx, player.ID)
	player.Skills, _ = ps.loadSkills(ctx, player.ID)
	player.Quests, _ = ps.loadQuests(ctx, player.ID)
	player.Achievements, _ = ps.loadAchievements(ctx, player.ID)
	
	return &player, nil
}

// UpdatePlayer updates player information
func (ps *PlayerService) UpdatePlayer(ctx context.Context, playerID string, req *UpdatePlayerRequest) (*Player, error) {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return nil, err
	}
	
	// Apply updates
	if req.Username != "" {
		player.Username = req.Username
	}
	if req.Title != "" {
		player.Title = req.Title
	}
	if req.TitleColor != "" {
		player.TitleColor = req.TitleColor
	}
	if req.Status != "" {
		player.Status = req.Status
	}
	if req.Metadata != nil {
		for k, v := range req.Metadata {
			player.Metadata[k] = v
		}
	}
	
	player.UpdatedAt = time.Now()
	
	// Update in database
	err = ps.updatePlayerInDB(ctx, player)
	if err != nil {
		return nil, err
	}
	
	// Update cache
	ps.cache.Set(ctx, player)
	
	return player, nil
}

// DeletePlayer soft-deletes a player
func (ps *PlayerService) DeletePlayer(ctx context.Context, playerID string) error {
	query := `UPDATE players SET is_deleted = true, updated_at = NOW() WHERE id = $1`
	
	result, err := ps.db.Exec(ctx, query, playerID)
	if err != nil {
		return err
	}
	
	if result.RowsAffected() == 0 {
		return errors.New("player not found")
	}
	
	// Delete from cache
	ps.cache.Delete(ctx, playerID)
	
	// Publish player deleted event
	ps.publishPlayerEvent(ctx, "player_deleted", &Player{ID: playerID})
	
	return nil
}

// AddExperience adds experience to a player and handles level ups
func (ps *PlayerService) AddExperience(ctx context.Context, playerID string, amount int) (*Player, error) {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return nil, err
	}
	
	player.Experience += amount
	
	// Check for level ups
	leveledUp := false
	for player.Experience >= player.ExperienceNext {
		player.Experience -= player.ExperienceNext
		player.Level++
		player.ExperienceNext = ps.calculateExperienceNeeded(player.Level)
		leveledUp = true
		
		// Increase stats on level up
		ps.applyLevelUpStats(player)
	}
	
	// Update database
	err = ps.updatePlayerExperience(ctx, player.ID, player.Level, player.Experience, player.ExperienceNext)
	if err != nil {
		return nil, err
	}
	
	// Update cache
	ps.cache.Set(ctx, player)
	
	// Handle level up events
	if leveledUp {
		ps.handleLevelUp(ctx, player)
	}
	
	return player, nil
}

// AddGold adds gold to a player
func (ps *PlayerService) AddGold(ctx context.Context, playerID string, amount int) error {
	query := `UPDATE players SET gold = gold + $1, updated_at = NOW() WHERE id = $2`
	
	result, err := ps.db.Exec(ctx, query, amount, playerID)
	if err != nil {
		return err
	}
	
	if result.RowsAffected() == 0 {
		return errors.New("player not found")
	}
	
	// Invalidate cache
	ps.cache.Delete(ctx, playerID)
	
	return nil
}

// RemoveGold removes gold from a player
func (ps *PlayerService) RemoveGold(ctx context.Context, playerID string, amount int) error {
	// Check if player has enough gold
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return err
	}
	
	if player.Gold < amount {
		return errors.New("insufficient gold")
	}
	
	query := `UPDATE players SET gold = gold - $1, updated_at = NOW() WHERE id = $2 AND gold >= $1`
	
	result, err := ps.db.Exec(ctx, query, amount, playerID)
	if err != nil {
		return err
	}
	
	if result.RowsAffected() == 0 {
		return errors.New("insufficient gold")
	}
	
	// Invalidate cache
	ps.cache.Delete(ctx, playerID)
	
	return nil
}

// UpdatePosition updates player's position in the world
func (ps *PlayerService) UpdatePosition(ctx context.Context, playerID string, position Position) error {
	query := `UPDATE players SET position_x = $1, position_y = $2, position_z = $3, 
	          zone_id = $4, updated_at = NOW() WHERE id = $5`
	
	_, err := ps.db.Exec(ctx, query, position.X, position.Y, position.Z, position.ZoneID, playerID)
	if err != nil {
		return err
	}
	
	// Update cache
	if player, err := ps.cache.Get(ctx, playerID); err == nil && player != nil {
		player.Position = position
		ps.cache.Set(ctx, player)
	}
	
	// Publish position update
	ps.publishPositionUpdate(ctx, playerID, position)
	
	return nil
}

// AddItem adds an item to player's inventory
func (ps *PlayerService) AddItem(ctx context.Context, playerID string, item *InventoryItem) error {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return err
	}
	
	// Check inventory space
	if len(player.Inventory) >= ps.config.MaxInventorySize {
		return errors.New("inventory is full")
	}
	
	// Check if item is stackable and already exists
	for _, invItem := range player.Inventory {
		if invItem.ItemID == item.ItemID && invItem.Metadata["stackable"] == true {
			invItem.Quantity += item.Quantity
			return ps.updateInventoryItem(ctx, playerID, invItem)
		}
	}
	
	// Add new item
	item.ID = generateItemID()
	item.AcquiredAt = time.Now()
	player.Inventory = append(player.Inventory, item)
	
	return ps.saveInventory(ctx, playerID, player.Inventory)
}

// RemoveItem removes an item from player's inventory
func (ps *PlayerService) RemoveItem(ctx context.Context, playerID string, itemID string, quantity int) error {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return err
	}
	
	for i, item := range player.Inventory {
		if item.ID == itemID {
			if item.Quantity < quantity {
				return errors.New("insufficient quantity")
			}
			
			if item.Quantity == quantity {
				// Remove item completely
				player.Inventory = append(player.Inventory[:i], player.Inventory[i+1:]...)
			} else {
				// Reduce quantity
				item.Quantity -= quantity
			}
			
			return ps.saveInventory(ctx, playerID, player.Inventory)
		}
	}
	
	return errors.New("item not found")
}

// EquipItem equips an item to a player
func (ps *PlayerService) EquipItem(ctx context.Context, playerID string, itemID string) error {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return err
	}
	
	var targetItem *InventoryItem
	var itemIndex int
	
	for i, item := range player.Inventory {
		if item.ID == itemID {
			targetItem = item
			itemIndex = i
			break
		}
	}
	
	if targetItem == nil {
		return errors.New("item not found in inventory")
	}
	
	slot := targetItem.Metadata["slot"].(string)
	if slot == "" {
		return errors.New("item cannot be equipped")
	}
	
	// Check if something is already equipped in that slot
	if existingItem, exists := player.Equipment[slot]; exists {
		// Unequip current item
		ps.UnequipItem(ctx, playerID, slot)
	}
	
	// Create equipment item
	equipItem := &EquipmentItem{
		ItemID:      targetItem.ItemID,
		Name:        targetItem.Name,
		Slot:        slot,
		Stats:       targetItem.Metadata["stats"].(map[string]int),
		Enhancement: 0,
		Quality:     targetItem.Metadata["quality"].(string),
	}
	
	player.Equipment[slot] = equipItem
	targetItem.Equipped = true
	
	// Update stats from equipment
	ps.updatePlayerStatsFromEquipment(player)
	
	// Save changes
	ps.saveInventory(ctx, playerID, player.Inventory)
	ps.updatePlayerEquipment(ctx, playerID, player.Equipment)
	ps.updatePlayerStats(ctx, playerID, player.Stats)
	
	return nil
}

// UnequipItem unequips an item from a player
func (ps *PlayerService) UnequipItem(ctx context.Context, playerID string, slot string) error {
	player, err := ps.GetPlayer(ctx, playerID)
	if err != nil {
		return err
	}
	
	equipItem, exists := player.Equipment[slot]
	if !exists {
		return errors.New("no item equipped in that slot")
	}
	
	// Find inventory item and mark as unequipped
	for _, invItem := range player.Inventory {
		if invItem.ItemID == equipItem.ItemID {
			invItem.Equipped = false
			break
		}
	}
	
	delete(player.Equipment, slot)
	
	// Update stats
	ps.updatePlayerStatsFromEquipment(player)
	
	// Save changes
	ps.saveInventory(ctx, playerID, player.Inventory)
	ps.updatePlayerEquipment(ctx, playerID, player.Equipment)
	ps.updatePlayerStats(ctx, playerID, player.Stats)
	
	return nil
}

// ========== PRIVATE HELPER METHODS ==========

// getStartingStats returns base stats for a character class
func (ps *PlayerService) getStartingStats(class string) PlayerStats {
	stats := PlayerStats{
		Strength:     5,
		Agility:      5,
		Intelligence: 5,
		Vitality:     5,
		Wisdom:       5,
		Defense:      5,
		MagicResist:  5,
		Luck:         5,
	}
	
	switch class {
	case "warrior":
		stats.Strength = 10
		stats.Vitality = 8
	case "mage":
		stats.Intelligence = 10
		stats.Wisdom = 8
	case "rogue":
		stats.Agility = 10
		stats.Luck = 8
	case "priest":
		stats.Wisdom = 10
		stats.Intelligence = 8
	}
	
	return stats
}

// getStartingSkills returns starting skills for a character class
func (ps *PlayerService) getStartingSkills(class string) []*Skill {
	skills := []*Skill{}
	
	switch class {
	case "warrior":
		skills = append(skills, &Skill{
			ID:          "skill_slash",
			Name:        "Slash",
			Level:       1,
			MaxLevel:    10,
			Cooldown:    1000,
			ManaCost:    10,
			Damage:      25,
			Description: "A powerful slash attack",
		})
	case "mage":
		skills = append(skills, &Skill{
			ID:          "skill_fireball",
			Name:        "Fireball",
			Level:       1,
			MaxLevel:    10,
			Cooldown:    2000,
			ManaCost:    20,
			Damage:      30,
			Description: "Hurl a fireball at your enemy",
		})
	case "rogue":
		skills = append(skills, &Skill{
			ID:          "skill_backstab",
			Name:        "Backstab",
			Level:       1,
			MaxLevel:    10,
			Cooldown:    3000,
			ManaCost:    15,
			Damage:      35,
			Description: "A deadly attack from behind",
		})
	}
	
	return skills
}

// addStartingItems adds starting items to a new player
func (ps *PlayerService) addStartingItems(ctx context.Context, player *Player) {
	// Add starter weapon
	weapon := &InventoryItem{
		ItemID:   "weapon_starter",
		Name:     "Starter Weapon",
		Quantity: 1,
		Slot:     0,
		Metadata: map[string]interface{}{
			"slot":      "weapon",
			"quality":   "common",
			"stackable": false,
			"stats": map[string]int{
				"damage": 5,
			},
		},
	}
	
	// Add health potions
	potion := &InventoryItem{
		ItemID:   "item_health_potion",
		Name:     "Health Potion",
		Quantity: 5,
		Slot:     1,
		Metadata: map[string]interface{}{
			"stackable": true,
			"heal":      50,
		},
	}
	
	ps.AddItem(ctx, player.ID, weapon)
	ps.AddItem(ctx, player.ID, potion)
}

// calculateExperienceNeeded calculates XP needed for next level
func (ps *PlayerService) calculateExperienceNeeded(level int) int {
	// Formula: 100 * (level ^ 1.5)
	return int(100 * float64(level*level))
}

// applyLevelUpStats increases stats when player levels up
func (ps *PlayerService) applyLevelUpStats(player *Player) {
	player.Stats.Strength += 2
	player.Stats.Agility += 2
	player.Stats.Intelligence += 2
	player.Stats.Vitality += 2
	player.Stats.Wisdom += 2
	
	player.MaxHP = 100 + player.Stats.Vitality*10
	player.MaxMana = 50 + player.Stats.Wisdom*5
	
	// Heal on level up
	player.HP = player.MaxHP
	player.Mana = player.MaxMana
}

// updatePlayerStatsFromEquipment recalculates stats based on equipped items
func (ps *PlayerService) updatePlayerStatsFromEquipment(player *Player) {
	// Reset to base stats (without equipment bonuses)
	baseStats := ps.getStartingStats("")
	
	for _, equip := range player.Equipment {
		for stat, bonus := range equip.Stats {
			switch stat {
			case "strength":
				baseStats.Strength += bonus
			case "agility":
				baseStats.Agility += bonus
			case "intelligence":
				baseStats.Intelligence += bonus
			case "vitality":
				baseStats.Vitality += bonus
			case "wisdom":
				baseStats.Wisdom += bonus
			case "defense":
				baseStats.Defense += bonus
			}
		}
	}
	
	player.Stats = baseStats
}

// handleLevelUp handles level up events
func (ps *PlayerService) handleLevelUp(ctx context.Context, player *Player) {
	// Publish level up event
	event := map[string]interface{}{
		"player_id": player.ID,
		"username":  player.Username,
		"level":     player.Level,
		"timestamp": time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(event)
	ps.redisClient.Publish(ctx, "player:level_up", eventJSON)
	
	// Grant achievement for reaching certain levels
	if player.Level == 10 {
		ps.unlockAchievement(ctx, player.ID, "achievement_level_10")
	}
}

// unlockAchievement unlocks an achievement for a player
func (ps *PlayerService) unlockAchievement(ctx context.Context, playerID string, achievementID string) error {
	achievement := &Achievement{
		ID:          achievementID,
		Name:        "Reached Level 10",
		Description: "Achieve level 10",
		Points:      100,
		UnlockedAt:  time.Now(),
		Progress:    1,
		Required:    1,
	}
	
	// Save to database
	query := `INSERT INTO player_achievements (player_id, achievement_id, name, points, unlocked_at)
	          VALUES ($1, $2, $3, $4, $5)`
	
	_, err := ps.db.Exec(ctx, query, playerID, achievementID, achievement.Name, achievement.Points, achievement.UnlockedAt)
	
	return err
}

// ========== DATABASE OPERATIONS ==========

func (ps *PlayerService) insertPlayer(ctx context.Context, player *Player) error {
	query := `INSERT INTO players (id, user_id, username, email, level, experience, gold, gems,
	          hp, max_hp, mana, max_mana, strength, agility, intelligence, vitality, wisdom,
	          defense, magic_resist, luck, position_x, position_y, position_z, zone_id,
	          title, title_color, status, created_at, updated_at, last_login, metadata)
	          VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16,
	          $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31)`
	
	metadataJSON, _ := json.Marshal(player.Metadata)
	
	_, err := ps.db.Exec(ctx, query,
		player.ID, player.UserID, player.Username, player.Email,
		player.Level, player.Experience, player.Gold, player.Gems,
		player.HP, player.MaxHP, player.Mana, player.MaxMana,
		player.Stats.Strength, player.Stats.Agility, player.Stats.Intelligence,
		player.Stats.Vitality, player.Stats.Wisdom, player.Stats.Defense,
		player.Stats.MagicResist, player.Stats.Luck,
		player.Position.X, player.Position.Y, player.Position.Z, player.Position.ZoneID,
		player.Title, player.TitleColor, player.Status,
		player.CreatedAt, player.UpdatedAt, player.LastLogin, metadataJSON,
	)
	
	return err
}

func (ps *PlayerService) queryPlayer(ctx context.Context, playerID string) (*Player, error) {
	query := `SELECT id, user_id, username, email, level, experience, gold, gems,
	          hp, max_hp, mana, max_mana, strength, agility, intelligence, vitality,
	          wisdom, defense, magic_resist, luck, position_x, position_y, position_z,
	          zone_id, guild_id, guild_role, title, title_color, status, created_at,
	          updated_at, last_login, last_logout, play_time, is_banned, metadata
	          FROM players WHERE id = $1 AND is_deleted = false`
	
	var player Player
	var posX, posY, posZ float64
	var zoneID string
	
	err := ps.db.QueryRow(ctx, query, playerID).Scan(
		&player.ID, &player.UserID, &player.Username, &player.Email,
		&player.Level, &player.Experience, &player.Gold, &player.Gems,
		&player.HP, &player.MaxHP, &player.Mana, &player.MaxMana,
		&player.Stats.Strength, &player.Stats.Agility, &player.Stats.Intelligence,
		&player.Stats.Vitality, &player.Stats.Wisdom, &player.Stats.Defense,
		&player.Stats.MagicResist, &player.Stats.Luck,
		&posX, &posY, &posZ, &zoneID,
		&player.GuildID, &player.GuildRole, &player.Title, &player.TitleColor,
		&player.Status, &player.CreatedAt, &player.UpdatedAt,
		&player.LastLogin, &player.LastLogout, &player.PlayTime,
		&player.IsBanned, &player.Metadata,
	)
	
	if err != nil {
		return nil, err
	}
	
	player.Position = Position{X: posX, Y: posY, Z: posZ, ZoneID: zoneID}
	player.ExperienceNext = ps.calculateExperienceNeeded(player.Level)
	
	return &player, nil
}

func (ps *PlayerService) updatePlayerInDB(ctx context.Context, player *Player) error {
	query := `UPDATE players SET username = $1, title = $2, title_color = $3, 
	          status = $4, metadata = $5, updated_at = $6 WHERE id = $7`
	
	metadataJSON, _ := json.Marshal(player.Metadata)
	
	_, err := ps.db.Exec(ctx, query, player.Username, player.Title, player.TitleColor,
		player.Status, metadataJSON, player.UpdatedAt, player.ID)
	
	return err
}

func (ps *PlayerService) updatePlayerExperience(ctx context.Context, playerID string, level, experience, experienceNext int) error {
	query := `UPDATE players SET level = $1, experience = $2, updated_at = NOW() WHERE id = $3`
	_, err := ps.db.Exec(ctx, query, level, experience, playerID)
	return err
}

func (ps *PlayerService) updatePlayerStats(ctx context.Context, playerID string, stats PlayerStats) error {
	query := `UPDATE players SET strength = $1, agility = $2, intelligence = $3,
	          vitality = $4, wisdom = $5, defense = $6, magic_resist = $7,
	          luck = $8, updated_at = NOW() WHERE id = $9`
	
	_, err := ps.db.Exec(ctx, query, 
		stats.Strength, stats.Agility, stats.Intelligence,
		stats.Vitality, stats.Wisdom, stats.Defense,
		stats.MagicResist, stats.Luck, playerID)
	
	return err}