// internal/services/combat/combat.go
package combat

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// CombatService handles all combat-related calculations and logic
type CombatService struct {
	redisClient *redis.Client
	config      *CombatConfig
	activeCombats map[string]*CombatInstance
	mu          sync.RWMutex
	damageCache  map[string]*CachedDamage
	cacheMu      sync.RWMutex
}

// CombatConfig holds configuration for the combat system
type CombatConfig struct {
	BaseDamageFormula    string  // Formula for base damage calculation
	CritMultiplier       float64 // Critical hit damage multiplier
	GlancingBlowChance   float64 // Chance for a glancing blow (reduced damage)
	GlancingBlowReduction float64 // Damage reduction for glancing blows
	MissChance           float64 // Base chance to miss
	MinDamagePercent     float64 // Minimum damage as percentage of max
	MaxDamagePercent     float64 // Maximum damage as percentage of max
	CombatLogTTL         time.Duration // How long to keep combat logs
	EnableAoE            bool    // Enable Area of Effect damage
	EnableDoT            bool    // Enable Damage over Time effects
	EnableHealing        bool    // Enable healing calculations
	EnableStatusEffects  bool    // Enable status effects (stun, poison, etc.)
}

// CombatInstance represents an active combat between entities
type CombatInstance struct {
	ID           string                 `json:"id"`
	AttackerID   string                 `json:"attacker_id"`
	TargetID     string                 `json:"target_id"`
	StartTime    time.Time              `json:"start_time"`
	LastHitTime  time.Time              `json:"last_hit_time"`
	Status       string                 `json:"status"` // active, ended, interrupted
	DamageDealt  int                    `json:"damage_dealt"`
	DamageTaken  int                    `json:"damage_taken"`
	Hits         int                    `json:"hits"`
	Crits        int                    `json:"crits"`
	Metadata     map[string]interface{} `json:"metadata"`
}

// Combatant represents an entity in combat (player, NPC, monster)
type Combatant struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type"` // player, npc, monster
	Level      int                    `json:"level"`
	HP         int                    `json:"hp"`
	MaxHP      int                    `json:"max_hp"`
	Mana       int                    `json:"mana"`
	MaxMana    int                    `json:"max_mana"`
	Stats      CombatStats            `json:"stats"`
	Equipment  map[string]interface{} `json:"equipment"`
	Buffs      []StatusEffect         `json:"buffs"`
	Debuffs    []StatusEffect         `json:"debuffs"`
	Position   Position               `json:"position"`
}

// CombatStats represents the combat attributes of an entity
type CombatStats struct {
	Strength     int     `json:"strength"`      // Physical damage
	Agility      int     `json:"agility"`       // Critical chance, dodge
	Intelligence int     `json:"intelligence"`  // Magic damage
	Vitality     int     `json:"vitality"`      // HP pool
	Wisdom       int     `json:"wisdom"`        // Mana pool, magic resist
	Defense      int     `json:"defense"`       // Physical mitigation
	MagicResist  int     `json:"magic_resist"`  // Magic mitigation
	CritChance   float64 `json:"crit_chance"`   // Chance to critical hit
	CritDamage   float64 `json:"crit_damage"`   // Critical damage multiplier
	HitChance    float64 `json:"hit_chance"`    // Chance to hit
	DodgeChance  float64 `json:"dodge_chance"`  // Chance to dodge
	AttackSpeed  float64 `json:"attack_speed"`  // Attacks per second
	AttackRange  float64 `json:"attack_range"`  // Maximum attack distance
}

// DamageEvent represents a damage event in combat
type DamageEvent struct {
	ID           string    `json:"id"`
	CombatID     string    `json:"combat_id"`
	SourceID     string    `json:"source_id"`
	TargetID     string    `json:"target_id"`
	BaseDamage   int       `json:"base_damage"`
	FinalDamage  int       `json:"final_damage"`
	DamageType   string    `json:"damage_type"` // physical, magical, true
	IsCrit       bool      `json:"is_crit"`
	IsGlancing   bool      `json:"is_glancing"`
	IsMiss       bool      `json:"is_miss"`
	Timestamp    time.Time `json:"timestamp"`
	AbilityID    string    `json:"ability_id,omitempty"`
	AbilityName  string    `json:"ability_name,omitempty"`
}

// CombatResult represents the result of a combat action
type CombatResult struct {
	Success      bool          `json:"success"`
	DamageEvent  *DamageEvent  `json:"damage_event,omitempty"`
	ErrorMessage string        `json:"error_message,omitempty"`
	TargetHP     int           `json:"target_hp,omitempty"`
	TargetMaxHP  int           `json:"target_max_hp,omitempty"`
	IsDefeated   bool          `json:"is_defeated"`
	Experience   int           `json:"experience,omitempty"`
	Loot         []LootItem    `json:"loot,omitempty"`
}

// StatusEffect represents a temporary effect on a combatant
type StatusEffect struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"` // buff, debuff, dot, hot
	Duration    time.Duration `json:"duration"`
	Remaining   time.Duration `json:"remaining"`
	Magnitude   int       `json:"magnitude"`
	StackCount  int       `json:"stack_count"`
	AppliedAt   time.Time `json:"applied_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	SourceID    string    `json:"source_id"`
}

// Position represents a location in the game world
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// LootItem represents an item dropped upon defeat
type LootItem struct {
	ItemID   string `json:"item_id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Chance   float64 `json:"chance"`
}

// CachedDamage caches damage calculations for performance
type CachedDamage struct {
	Damage     int
	Timestamp  time.Time
	SourceStats CombatStats
	TargetStats CombatStats
}

// DefaultCombatConfig returns default combat configuration
func DefaultCombatConfig() *CombatConfig {
	return &CombatConfig{
		BaseDamageFormula:    "attack - defense",
		CritMultiplier:       1.5,
		GlancingBlowChance:   0.1,
		GlancingBlowReduction: 0.5,
		MissChance:           0.05,
		MinDamagePercent:     0.8,
		MaxDamagePercent:     1.2,
		CombatLogTTL:         1 * time.Hour,
		EnableAoE:            true,
		EnableDoT:            true,
		EnableHealing:        true,
		EnableStatusEffects:  true,
	}
}

// NewCombatService creates a new combat service instance
func NewCombatService(redisClient *redis.Client, config *CombatConfig) *CombatService {
	if config == nil {
		config = DefaultCombatConfig()
	}
	
	return &CombatService{
		redisClient:    redisClient,
		config:         config,
		activeCombats:  make(map[string]*CombatInstance),
		damageCache:    make(map[string]*CachedDamage),
	}
}

// CalculateDamage calculates damage between two combatants
func (cs *CombatService) CalculateDamage(ctx context.Context, source, target *Combatant, abilityID string) (*DamageEvent, error) {
	// Check cache first
	cacheKey := fmt.Sprintf("%s:%s:%s", source.ID, target.ID, abilityID)
	cs.cacheMu.RLock()
	if cached, exists := cs.damageCache[cacheKey]; exists && time.Since(cached.Timestamp) < 5*time.Second {
		cs.cacheMu.RUnlock()
		return cs.createDamageEvent(source, target, cached.Damage, abilityID, false, false), nil
	}
	cs.cacheMu.RUnlock()
	
	// Calculate hit chance
	if !cs.calculateHit(source, target) {
		return cs.createDamageEvent(source, target, 0, abilityID, false, true), nil
	}
	
	// Calculate base damage
	baseDamage := cs.calculateBaseDamage(source, target)
	
	// Apply damage variance
	damage := cs.applyDamageVariance(baseDamage)
	
	// Check for critical hit
	isCrit := cs.isCriticalHit(source)
	if isCrit {
		damage = int(float64(damage) * cs.config.CritMultiplier)
	}
	
	// Check for glancing blow
	isGlancing := cs.isGlancingBlow()
	if isGlancing {
		damage = int(float64(damage) * cs.config.GlancingBlowReduction)
	}
	
	// Apply defense mitigation
	damage = cs.applyDefenseMitigation(damage, target)
	
	// Ensure minimum damage
	if damage < 1 {
		damage = 1
	}
	
	// Cache result
	cs.cacheMu.Lock()
	cs.damageCache[cacheKey] = &CachedDamage{
		Damage:      damage,
		Timestamp:   time.Now(),
		SourceStats: source.Stats,
		TargetStats: target.Stats,
	}
	cs.cacheMu.Unlock()
	
	return cs.createDamageEvent(source, target, damage, abilityID, isCrit, false), nil
}

// ApplyDamage applies damage to a target and returns the result
func (cs *CombatService) ApplyDamage(ctx context.Context, combatID string, source, target *Combatant, damageEvent *DamageEvent) (*CombatResult, error) {
	// Get or create combat instance
	combat := cs.getOrCreateCombat(combatID, source.ID, target.ID)
	
	// Apply damage to target
	target.HP -= damageEvent.FinalDamage
	if target.HP < 0 {
		target.HP = 0
	}
	
	// Update combat statistics
	combat.DamageDealt += damageEvent.FinalDamage
	combat.DamageTaken = 0 // Will be updated when target attacks back
	combat.Hits++
	if damageEvent.IsCrit {
		combat.Crits++
	}
	combat.LastHitTime = time.Now()
	
	// Store damage event in Redis
	cs.storeDamageEvent(ctx, damageEvent)
	
	// Check if target is defeated
	isDefeated := target.HP <= 0
	if isDefeated {
		combat.Status = "ended"
		cs.endCombat(ctx, combatID)
	}
	
	// Calculate experience if defeated
	var experience int
	var loot []LootItem
	if isDefeated && target.Type == "monster" {
		experience = cs.calculateExperience(source, target)
		loot = cs.generateLoot(target)
	}
	
	result := &CombatResult{
		Success:     true,
		DamageEvent: damageEvent,
		TargetHP:    target.HP,
		TargetMaxHP: target.MaxHP,
		IsDefeated:  isDefeated,
		Experience:  experience,
		Loot:        loot,
	}
	
	// Update combatant status in Redis
	cs.updateCombatantStatus(ctx, target)
	
	// Publish combat event
	cs.publishCombatEvent(ctx, damageEvent, result)
	
	return result, nil
}

// CalculateHealing calculates healing amount
func (cs *CombatService) CalculateHealing(source, target *Combatant, abilityID string, healAmount int) int {
	if !cs.config.EnableHealing {
		return 0
	}
	
	// Base healing
	healing := healAmount
	
	// Apply intelligence bonus for magical healing
	if abilityID == "spell_heal" {
		healing += source.Stats.Intelligence * 2
	}
	
	// Cap at max HP
	if target.HP+healing > target.MaxHP {
		healing = target.MaxHP - target.HP
	}
	
	if healing < 0 {
		healing = 0
	}
	
	return healing
}

// ApplyHealing applies healing to a target
func (cs *CombatService) ApplyHealing(ctx context.Context, source, target *Combatant, healAmount int) error {
	healing := cs.CalculateHealing(source, target, "heal", healAmount)
	
	target.HP += healing
	
	// Store healing event
	healEvent := map[string]interface{}{
		"id":         generateCombatID(),
		"source_id":  source.ID,
		"target_id":  target.ID,
		"amount":     healing,
		"timestamp":  time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(healEvent)
	cs.redisClient.Publish(ctx, "combat:heal", eventJSON)
	
	return nil
}

// ApplyStatusEffect applies a status effect to a combatant
func (cs *CombatService) ApplyStatusEffect(ctx context.Context, target *Combatant, effect *StatusEffect) error {
	if !cs.config.EnableStatusEffects {
		return nil
	}
	
	effect.AppliedAt = time.Now()
	effect.ExpiresAt = time.Now().Add(effect.Duration)
	effect.Remaining = effect.Duration
	
	// Check if effect already exists
	for i, existing := range target.Buffs {
		if existing.ID == effect.ID {
			// Stack effect
			target.Buffs[i].StackCount++
			target.Buffs[i].Remaining = effect.Duration
			return nil
		}
	}
	
	if effect.Type == "buff" {
		target.Buffs = append(target.Buffs, *effect)
	} else if effect.Type == "debuff" || effect.Type == "dot" {
		target.Debuffs = append(target.Debuffs, *effect)
	}
	
	// Store effect in Redis
	effectKey := fmt.Sprintf("effect:%s:%s", target.ID, effect.ID)
	effectJSON, _ := json.Marshal(effect)
	cs.redisClient.Set(ctx, effectKey, effectJSON, effect.Duration)
	
	return nil
}

// ProcessDamageOverTime processes DoT effects on a combatant
func (cs *CombatService) ProcessDamageOverTime(ctx context.Context, combatant *Combatant) []*DamageEvent {
	if !cs.config.EnableDoT {
		return nil
	}
	
	var damageEvents []*DamageEvent
	now := time.Now()
	
	for i := len(combatant.Debuffs) - 1; i >= 0; i-- {
		effect := &combatant.Debuffs[i]
		
		if effect.Type != "dot" {
			continue
		}
		
		// Check if effect has expired
		if now.After(effect.ExpiresAt) {
			combatant.Debuffs = append(combatant.Debuffs[:i], combatant.Debuffs[i+1:]...)
			continue
		}
		
		// Apply DoT damage
		damage := effect.Magnitude * effect.StackCount
		combatant.HP -= damage
		
		if combatant.HP < 0 {
			combatant.HP = 0
		}
		
		damageEvent := &DamageEvent{
			ID:          generateDamageID(),
			SourceID:    effect.SourceID,
			TargetID:    combatant.ID,
			BaseDamage:  damage,
			FinalDamage: damage,
			DamageType:  "magical",
			IsCrit:      false,
			IsGlancing:  false,
			IsMiss:      false,
			Timestamp:   now,
			AbilityID:   effect.ID,
			AbilityName: effect.Name,
		}
		
		damageEvents = append(damageEvents, damageEvent)
		cs.storeDamageEvent(ctx, damageEvent)
	}
	
	return damageEvents
}

// CalculateAreaDamage calculates AoE damage for multiple targets
func (cs *CombatService) CalculateAreaDamage(ctx context.Context, source *Combatant, center Position, radius float64, targets []*Combatant, abilityID string) []*DamageEvent {
	if !cs.config.EnableAoE {
		return nil
	}
	
	var damageEvents []*DamageEvent
	
	for _, target := range targets {
		// Calculate distance to center
		distance := calculateDistance(center, target.Position)
		
		if distance <= radius {
			// Calculate damage falloff based on distance
			falloff := 1.0 - (distance / radius)
			damageEvent, err := cs.CalculateDamage(ctx, source, target, abilityID)
			if err == nil {
				damageEvent.FinalDamage = int(float64(damageEvent.FinalDamage) * falloff)
				damageEvents = append(damageEvents, damageEvent)
			}
		}
	}
	
	return damageEvents
}

// ========== PRIVATE CALCULATION METHODS ==========

// calculateBaseDamage calculates the base damage before mitigation
func (cs *CombatService) calculateBaseDamage(source, target *Combatant) int {
	// Physical damage calculation
	attackPower := source.Stats.Strength * 2
	defense := target.Stats.Defense
	
	baseDamage := attackPower - defense
	
	// Add weapon damage if equipped
	if weapon, ok := source.Equipment["weapon"]; ok {
		if weaponDamage, ok := weapon.(map[string]interface{})["damage"].(int); ok {
			baseDamage += weaponDamage
		}
	}
	
	if baseDamage < 1 {
		baseDamage = 1
	}
	
	return baseDamage
}

// applyDamageVariance applies random variance to damage
func (cs *CombatService) applyDamageVariance(damage int) int {
	minDamage := int(float64(damage) * cs.config.MinDamagePercent)
	maxDamage := int(float64(damage) * cs.config.MaxDamagePercent)
	
	if minDamage > maxDamage {
		minDamage, maxDamage = maxDamage, minDamage
	}
	
	if minDamage == maxDamage {
		return minDamage
	}
	
	return minDamage + rand.Intn(maxDamage-minDamage)
}

// applyDefenseMitigation applies defense and resistance mitigation
func (cs *CombatService) applyDefenseMitigation(damage int, target *Combatant) int {
	// Physical damage reduction
	mitigation := float64(target.Stats.Defense) / (float64(target.Stats.Defense) + 100)
	damage = int(float64(damage) * (1 - mitigation))
	
	// Apply armor if equipped
	if armor, ok := target.Equipment["armor"]; ok {
		if armorValue, ok := armor.(map[string]interface{})["defense"].(int); ok {
			armorMitigation := float64(armorValue) / (float64(armorValue) + 100)
			damage = int(float64(damage) * (1 - armorMitigation))
		}
	}
	
	return damage
}

// calculateHit determines if an attack hits the target
func (cs *CombatService) calculateHit(source, target *Combatant) bool {
	hitChance := source.Stats.HitChance
	if hitChance == 0 {
		hitChance = 0.95 // Default hit chance
	}
	
	// Apply dodge chance from target
	dodgeChance := target.Stats.DodgeChance
	finalHitChance := hitChance - dodgeChance
	
	// Apply base miss chance
	finalHitChance -= cs.config.MissChance
	
	if finalHitChance > 0.95 {
		finalHitChance = 0.95
	}
	if finalHitChance < 0.05 {
		finalHitChance = 0.05
	}
	
	return rand.Float64() < finalHitChance
}

// isCriticalHit determines if an attack is a critical hit
func (cs *CombatService) isCriticalHit(source *Combatant) bool {
	critChance := source.Stats.CritChance
	if critChance == 0 {
		critChance = 0.05 // Default crit chance
	}
	
	return rand.Float64() < critChance
}

// isGlancingBlow determines if an attack is a glancing blow
func (cs *CombatService) isGlancingBlow() bool {
	return rand.Float64() < cs.config.GlancingBlowChance
}

// calculateExperience calculates experience gained from defeating an enemy
func (cs *CombatService) calculateExperience(source, target *Combatant) int {
	baseExp := 100
	
	// Level difference modifier
	levelDiff := target.Level - source.Level
	modifier := 1.0
	
	if levelDiff > 0 {
		modifier = 1.0 + float64(levelDiff)*0.2
	} else if levelDiff < 0 {
		modifier = math.Max(0.1, 1.0+float64(levelDiff)*0.1)
	}
	
	experience := int(float64(baseExp) * modifier)
	
	// Cap experience
	if experience > 500 {
		experience = 500
	}
	
	return experience
}

// generateLoot generates random loot from a defeated enemy
func (cs *CombatService) generateLoot(target *Combatant) []LootItem {
	var loot []LootItem
	
	// This would be configured per monster type
	// Example loot table
	possibleLoot := []LootItem{
		{ItemID: "gold", Name: "Gold Coins", Quantity: 10, Chance: 1.0},
		{ItemID: "health_potion", Name: "Health Potion", Quantity: 1, Chance: 0.3},
		{ItemID: "mana_potion", Name: "Mana Potion", Quantity: 1, Chance: 0.2},
	}
	
	for _, item := range possibleLoot {
		if rand.Float64() < item.Chance {
			loot = append(loot, item)
		}
	}
	
	return loot
}

// ========== COMBAT INSTANCE MANAGEMENT ==========

// getOrCreateCombat gets an existing combat or creates a new one
func (cs *CombatService) getOrCreateCombat(combatID, attackerID, targetID string) *CombatInstance {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	if combat, exists := cs.activeCombats[combatID]; exists {
		return combat
	}
	
	combat := &CombatInstance{
		ID:          combatID,
		AttackerID:  attackerID,
		TargetID:    targetID,
		StartTime:   time.Now(),
		LastHitTime: time.Now(),
		Status:      "active",
		Metadata:    make(map[string]interface{}),
	}
	
	cs.activeCombats[combatID] = combat
	return combat
}

// endCombat ends an active combat instance
func (cs *CombatService) endCombat(ctx context.Context, combatID string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	
	if combat, exists := cs.activeCombats[combatID]; exists {
		combat.Status = "ended"
		delete(cs.activeCombats, combatID)
		
		// Store combat record in Redis
		combatJSON, _ := json.Marshal(combat)
		cs.redisClient.Set(ctx, fmt.Sprintf("combat:%s", combatID), combatJSON, cs.config.CombatLogTTL)
	}
}

// createDamageEvent creates a new damage event object
func (cs *CombatService) createDamageEvent(source, target *Combatant, damage int, abilityID string, isCrit, isMiss bool) *DamageEvent {
	return &DamageEvent{
		ID:          generateDamageID(),
		SourceID:    source.ID,
		TargetID:    target.ID,
		BaseDamage:  damage,
		FinalDamage: damage,
		DamageType:  "physical",
		IsCrit:      isCrit,
		IsGlancing:  false,
		IsMiss:      isMiss,
		Timestamp:   time.Now(),
		AbilityID:   abilityID,
	}
}

// storeDamageEvent stores a damage event in Redis
func (cs *CombatService) storeDamageEvent(ctx context.Context, event *DamageEvent) {
	eventKey := fmt.Sprintf("damage:%s:%s", event.SourceID, event.TargetID)
	eventJSON, _ := json.Marshal(event)
	cs.redisClient.LPush(ctx, eventKey, eventJSON)
	cs.redisClient.LTrim(ctx, eventKey, 0, 99) // Keep last 100 events
	cs.redisClient.Expire(ctx, eventKey, cs.config.CombatLogTTL)
}

// updateCombatantStatus updates combatant status in Redis
func (cs *CombatService) updateCombatantStatus(ctx context.Context, combatant *Combatant) {
	statusKey := fmt.Sprintf("combatant:%s", combatant.ID)
	statusJSON, _ := json.Marshal(map[string]interface{}{
		"hp":         combatant.HP,
		"max_hp":     combatant.MaxHP,
		"position":   combatant.Position,
		"updated_at": time.Now().Unix(),
	})
	cs.redisClient.Set(ctx, statusKey, statusJSON, 5*time.Minute)
}

// publishCombatEvent publishes a combat event to Redis for real-time updates
func (cs *CombatService) publishCombatEvent(ctx context.Context, event *DamageEvent, result *CombatResult) {
	combatEvent := map[string]interface{}{
		"type":          "damage",
		"source_id":     event.SourceID,
		"target_id":     event.TargetID,
		"damage":        event.FinalDamage,
		"is_crit":       event.IsCrit,
		"target_hp":     result.TargetHP,
		"target_max_hp": result.TargetMaxHP,
		"is_defeated":   result.IsDefeated,
		"timestamp":     event.Timestamp.Unix(),
	}
	
	eventJSON, _ := json.Marshal(combatEvent)
	cs.redisClient.Publish(ctx, "combat:events", eventJSON)
}

// ========== PUBLIC API METHODS ==========

// StartCombat initiates combat between two entities
func (cs *CombatService) StartCombat(ctx context.Context, attackerID, targetID string) (*CombatInstance, error) {
	combatID := generateCombatID()
	
	combat := &CombatInstance{
		ID:          combatID,
		AttackerID:  attackerID,
		TargetID:    targetID,
		StartTime:   time.Now(),
		LastHitTime: time.Now(),
		Status:      "active",
		Metadata:    make(map[string]interface{}),
	}
	
	cs.mu.Lock()
	cs.activeCombats[combatID] = combat
	cs.mu.Unlock()
	
	// Publish combat start event
	startEvent := map[string]interface{}{
		"type":        "combat_start",
		"combat_id":   combatID,
		"attacker_id": attackerID,
		"target_id":   targetID,
		"timestamp":   time.Now().Unix(),
	}
	
	eventJSON, _ := json.Marshal(startEvent)
	cs.redisClient.Publish(ctx, "combat:start", eventJSON)
	
	return combat, nil
}

// GetCombatInstance retrieves a combat instance by ID
func (cs *CombatService) GetCombatInstance(ctx context.Context, combatID string) (*CombatInstance, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	
	if combat, exists := cs.activeCombats[combatID]; exists {
		return combat, nil
	}
	
	// Try to get from Redis
	combatJSON, err := cs.redisClient.Get(ctx, fmt.Sprintf("combat:%s", combatID)).Result()
	if err != nil {
		return nil, fmt.Errorf("combat not found")
	}
	
	var combat CombatInstance
	if err := json.Unmarshal([]byte(combatJSON), &combat); err != nil {
		return nil, err
	}
	
	return &combat, nil
}

// GetCombatHistory retrieves combat history between two entities
func (cs *CombatService) GetCombatHistory(ctx context.Context, entityID1, entityID2 string, limit int) ([]*DamageEvent, error) {
	eventKey := fmt.Sprintf("damage:%s:%s", entityID1, entityID2)
	
	eventJSONs, err := cs.redisClient.LRange(ctx, eventKey, 0, int64(limit-1)).Result()
	if err != nil {
		return nil, err
	}
	
	var events []*DamageEvent
	for _, eventJSON := range eventJSONs {
		var event DamageEvent
		if err := json.Unmarshal([]byte(eventJSON), &event); err == nil {
			events = append(events, &event)
		}
	}
	
	return events, nil
}

// GetCombatStats returns combat statistics for an entity
func (cs *CombatService) GetCombatStats(ctx context.Context, entityID string) (map[string]interface{}, error) {
	statsKey := fmt.Sprintf("combat:stats:%s", entityID)
	
	statsJSON, err := cs.redisClient.Get(ctx, statsKey).Result()
	if err != nil {
		// Return default stats
		return map[string]interface{}{
			"total_damage_dealt": 0,
			"total_damage_taken": 0,
			"total_kills":        0,
			"total_deaths":       0,
			"critical_hits":      0,
			"combat_count":       0,
		}, nil
	}
	
	var stats map[string]interface{}
	if err := json.Unmarshal([]byte(statsJSON), &stats); err != nil {
		return nil, err
	}
	
	return stats, nil
}

// UpdateCombatStats updates combat statistics for an entity
func (cs *CombatService) UpdateCombatStats(ctx context.Context, entityID string, stats map[string]interface{}) error {
	statsKey := fmt.Sprintf("combat:stats:%s", entityID)
	
	// Get existing stats
	existing, _ := cs.GetCombatStats(ctx, entityID)
	
	// Merge new stats
	for key, value := range stats {
		if existingValue, ok := existing[key]; ok {
			switch v := value.(type) {
			case int:
				existing[key] = existingValue.(int) + v
			case float64:
				existing[key] = existingValue.(float64) + v
			default:
				existing[key] = value
			}
		} else {
			existing[key] = value
		}
	}
	
	statsJSON, _ := json.Marshal(existing)
	return cs.redisClient.Set(ctx, statsKey, statsJSON, 0).Err()
}

// ========== HELPER FUNCTIONS ==========

// generateCombatID generates a unique combat instance ID
func generateCombatID() string {
	return fmt.Sprintf("combat_%d_%s", time.Now().UnixNano(), randomString(8))
}

// generateDamageID generates a unique damage event ID
func generateDamageID() string {
	return fmt.Sprintf("dmg_%d_%s", time.Now().UnixNano(), randomString(6))
}

// randomString generates a random string of specified length
func randomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return string(b)
}

// calculateDistance calculates Euclidean distance between two positions
func calculateDistance(pos1, pos2 Position) float64 {
	dx := pos1.X - pos2.X
	dy := pos1.Y - pos2.Y
	dz := pos1.Z - pos2.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}