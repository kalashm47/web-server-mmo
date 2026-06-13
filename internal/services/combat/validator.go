// internal/services/combat/validator.go
package combat

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// AntiCheatValidator handles anti-cheat validation for combat actions
type AntiCheatValidator struct {
	redisClient *redis.Client
	config      *ValidatorConfig
	playerStats map[string]*PlayerBehaviorProfile
	mu          sync.RWMutex
	alertChan   chan *CheatAlert
}

// ValidatorConfig holds configuration for the anti-cheat system
type ValidatorConfig struct {
	// Damage validation
	MaxDamagePerHit      int     // Maximum allowed damage per hit
	MaxDamagePerSecond   int     // Maximum DPS allowed
	DamageVarianceTolerance float64 // Allowed variance from expected damage

	// Speed validation
	MaxAttackSpeed       float64 // Maximum attacks per second
	MaxMovementSpeed     float64 // Maximum movement speed (units/sec)
	MinActionCooldown    int64   // Minimum cooldown between actions (ms)

	// Position validation
	MaxTeleportDistance  float64 // Maximum allowed teleport distance
	MaxPositionChangeRate float64 // Maximum position change per second

	// Resource validation
	MaxHealthRegenRate   int     // Max HP regen per second
	MaxManaRegenRate     int     // Max MP regen per second
	MaxResourceChangeRate int    // Max resource change per second

	// Statistical validation
	MaxCriticalRate      float64 // Maximum critical hit rate (%)
	MaxHitRate           float64 // Maximum hit rate (%)
	MinHitRate           float64 // Minimum hit rate (%)
	
	// Cooldown validation
	AbilityCooldowns     map[string]int64 // Ability ID -> cooldown in ms
	
	// Reporting
	EnableAutoBan        bool    // Auto-ban on repeated violations
	ViolationThreshold   int     // Number of violations before action
	BanDuration          time.Duration
	AlertWebhookURL      string
}

// PlayerBehaviorProfile tracks player behavior for anomaly detection
type PlayerBehaviorProfile struct {
	PlayerID          string                        `json:"player_id"`
	AverageDamage     float64                       `json:"average_damage"`
	AverageAttackSpeed float64                      `json:"average_attack_speed"`
	CriticalRate      float64                       `json:"critical_rate"`
	HitRate           float64                       `json:"hit_rate"`
	DamageHistory     []*DamageRecord               `json:"damage_history"`
	ActionHistory     []*ActionRecord               `json:"action_history"`
	ViolationCount    int                           `json:"violation_count"`
	LastAlertTime     time.Time                     `json:"last_alert_time"`
	Flagged           bool                          `json:"flagged"`
	CheatScore        float64                       `json:"cheat_score"`
	SuspicionLevel    string                        `json:"suspicion_level"` // low, medium, high, critical
	Metadata          map[string]interface{}        `json:"metadata"`
}

// DamageRecord represents a recorded damage event for validation
type DamageRecord struct {
	Timestamp    time.Time `json:"timestamp"`
	Damage       int       `json:"damage"`
	TargetID     string    `json:"target_id"`
	AbilityID    string    `json:"ability_id"`
	IsCrit       bool      `json:"is_crit"`
	ExpectedDamage int     `json:"expected_damage"`
	Deviation    float64   `json:"deviation"`
}

// ActionRecord represents a recorded player action
type ActionRecord struct {
	Timestamp   time.Time `json:"timestamp"`
	ActionType  string    `json:"action_type"` // attack, move, cast, heal
	Cooldown    int64     `json:"cooldown"`
	Position    Position  `json:"position"`
	TargetID    string    `json:"target_id"`
}

// CheatAlert represents a detected cheating attempt
type CheatAlert struct {
	ID            string                 `json:"id"`
	PlayerID      string                 `json:"player_id"`
	ViolationType string                 `json:"violation_type"` // damage_hack, speed_hack, god_mode, etc.
	Severity      string                 `json:"severity"`       // low, medium, high, critical
	Details       map[string]interface{} `json:"details"`
	Timestamp     time.Time              `json:"timestamp"`
	AutoBanned    bool                   `json:"auto_banned"`
}

// ValidationResult represents the result of validating an action
type ValidationResult struct {
	Valid       bool     `json:"valid"`
	Reason      string   `json:"reason"`
	AdjustedValue interface{} `json:"adjusted_value,omitempty"`
	Alert       *CheatAlert `json:"alert,omitempty"`
}

// DefaultValidatorConfig returns default validation configuration
func DefaultValidatorConfig() *ValidatorConfig {
	return &ValidatorConfig{
		MaxDamagePerHit:        5000,
		MaxDamagePerSecond:     10000,
		DamageVarianceTolerance: 0.3, // 30% variance allowed
		MaxAttackSpeed:         5.0,  // 5 attacks per second max
		MaxMovementSpeed:       20.0, // 20 units per second
		MinActionCooldown:      500,  // 500ms minimum cooldown
		MaxTeleportDistance:    100,  // 100 units max teleport
		MaxPositionChangeRate:  50,   // 50 units per second max
		MaxHealthRegenRate:     100,  // 100 HP per second
		MaxManaRegenRate:       50,   // 50 MP per second
		MaxResourceChangeRate:  200,  // 200 resource per second
		MaxCriticalRate:        0.5,  // 50% max crit rate
		MaxHitRate:             0.95, // 95% max hit rate
		MinHitRate:             0.05, // 5% min hit rate
		AbilityCooldowns:       make(map[string]int64),
		EnableAutoBan:          false,
		ViolationThreshold:     5,
		BanDuration:            24 * time.Hour,
	}
}

// NewAntiCheatValidator creates a new anti-cheat validator
func NewAntiCheatValidator(redisClient *redis.Client, config *ValidatorConfig) *AntiCheatValidator {
	if config == nil {
		config = DefaultValidatorConfig()
	}
	
	return &AntiCheatValidator{
		redisClient: redisClient,
		config:      config,
		playerStats: make(map[string]*PlayerBehaviorProfile),
		alertChan:   make(chan *CheatAlert, 100),
	}
}

// ValidateDamage validates a damage event
func (acv *AntiCheatValidator) ValidateDamage(ctx context.Context, damageEvent *DamageEvent, source, target *Combatant) *ValidationResult {
	// Get or create player profile
	profile := acv.getOrCreateProfile(source.ID)
	
	// Calculate expected damage
	expectedDamage := acv.calculateExpectedDamage(source, target, damageEvent.AbilityID)
	
	// Calculate deviation
	deviation := float64(damageEvent.FinalDamage-expectedDamage) / float64(expectedDamage)
	
	// Record damage for analysis
	record := &DamageRecord{
		Timestamp:      damageEvent.Timestamp,
		Damage:         damageEvent.FinalDamage,
		TargetID:       damageEvent.TargetID,
		AbilityID:      damageEvent.AbilityID,
		IsCrit:         damageEvent.IsCrit,
		ExpectedDamage: expectedDamage,
		Deviation:      deviation,
	}
	
	acv.addDamageRecord(source.ID, record)
	
	// Check for damage anomalies
	if damageEvent.FinalDamage > acv.config.MaxDamagePerHit {
		return acv.createViolationResult("damage_hack", "high", map[string]interface{}{
			"damage":         damageEvent.FinalDamage,
			"max_allowed":    acv.config.MaxDamagePerHit,
			"expected":       expectedDamage,
			"deviation":      deviation,
		})
	}
	
	// Check deviation from expected damage
	if math.Abs(deviation) > acv.config.DamageVarianceTolerance {
		return acv.createViolationResult("damage_anomaly", "medium", map[string]interface{}{
			"damage":      damageEvent.FinalDamage,
			"expected":    expectedDamage,
			"deviation":   deviation,
			"tolerance":   acv.config.DamageVarianceTolerance,
		})
	}
	
	// Check DPS
	dps := acv.calculateCurrentDPS(source.ID)
	if dps > acv.config.MaxDamagePerSecond {
		return acv.createViolationResult("dps_exceeded", "medium", map[string]interface{}{
			"current_dps": dps,
			"max_dps":     acv.config.MaxDamagePerSecond,
		})
	}
	
	// Update profile statistics
	acv.updateProfileStats(source.ID)
	
	return &ValidationResult{Valid: true}
}

// ValidateAttackSpeed validates attack speed
func (acv *AntiCheatValidator) ValidateAttackSpeed(ctx context.Context, playerID string, actionType string) *ValidationResult {
	profile := acv.getOrCreateProfile(playerID)
	
	// Check cooldown
	lastAction := acv.getLastAction(playerID, actionType)
	if lastAction != nil {
		timeSinceLast := time.Since(lastAction.Timestamp).Milliseconds()
		minCooldown := acv.config.MinActionCooldown
		
		// Check ability-specific cooldown
		if cooldown, exists := acv.config.AbilityCooldowns[actionType]; exists {
			minCooldown = cooldown
		}
		
		if timeSinceLast < minCooldown {
			return acv.createViolationResult("speed_hack", "high", map[string]interface{}{
				"action":         actionType,
				"time_since_ms":  timeSinceLast,
				"min_cooldown_ms": minCooldown,
			})
		}
	}
	
	// Record action
	record := &ActionRecord{
		Timestamp:  time.Now(),
		ActionType: actionType,
	}
	acv.addActionRecord(playerID, record)
	
	// Calculate attack speed
	attackSpeed := acv.calculateAttackSpeed(playerID)
	if attackSpeed > acv.config.MaxAttackSpeed {
		return acv.createViolationResult("attack_speed_hack", "high", map[string]interface{}{
			"attack_speed": attackSpeed,
			"max_speed":    acv.config.MaxAttackSpeed,
		})
	}
	
	return &ValidationResult{Valid: true}
}

// ValidateMovement validates player movement
func (acv *AntiCheatValidator) ValidateMovement(ctx context.Context, playerID string, oldPos, newPos Position, deltaTime float64) *ValidationResult {
	// Calculate movement speed
	distance := calculateDistance(oldPos, newPos)
	speed := distance / deltaTime
	
	if speed > acv.config.MaxMovementSpeed {
		return acv.createViolationResult("speed_hack", "high", map[string]interface{}{
			"speed":          speed,
			"distance":       distance,
			"delta_time":     deltaTime,
			"max_speed":      acv.config.MaxMovementSpeed,
		})
	}
	
	// Check for teleportation (too large of a jump)
	if distance > acv.config.MaxTeleportDistance {
		return acv.createViolationResult("teleport_hack", "critical", map[string]interface{}{
			"distance":           distance,
			"max_teleport_dist":  acv.config.MaxTeleportDistance,
			"old_position":       oldPos,
			"new_position":       newPos,
		})
	}
	
	// Check position change rate
	positionChangeRate := distance / deltaTime
	if positionChangeRate > acv.config.MaxPositionChangeRate {
		return acv.createViolationResult("position_hack", "medium", map[string]interface{}{
			"change_rate":    positionChangeRate,
			"max_change_rate": acv.config.MaxPositionChangeRate,
		})
	}
	
	return &ValidationResult{Valid: true}
}

// ValidateResourceChange validates HP/MP changes
func (acv *AntiCheatValidator) ValidateResourceChange(ctx context.Context, playerID string, resourceType string, oldValue, newValue int, deltaTime float64) *ValidationResult {
	change := newValue - oldValue
	changeRate := float64(change) / deltaTime
	
	var maxRate int
	if resourceType == "hp" {
		maxRate = acv.config.MaxHealthRegenRate
	} else {
		maxRate = acv.config.MaxManaRegenRate
	}
	
	// Check if healing is too fast
	if change > 0 && changeRate > float64(maxRate) {
		return acv.createViolationResult("god_mode", "critical", map[string]interface{}{
			"resource_type": resourceType,
			"change":        change,
			"change_rate":   changeRate,
			"max_rate":      maxRate,
		})
	}
	
	// Check resource change rate (for both gain and loss)
	absChangeRate := math.Abs(changeRate)
	if absChangeRate > float64(acv.config.MaxResourceChangeRate) {
		return acv.createViolationResult("resource_hack", "high", map[string]interface{}{
			"resource_type":  resourceType,
			"change":         change,
			"change_rate":    changeRate,
			"max_rate":       acv.config.MaxResourceChangeRate,
		})
	}
	
	return &ValidationResult{Valid: true}
}

// ValidateHitChance validates hit/miss probability
func (acv *AntiCheatValidator) ValidateHitChance(ctx context.Context, source *Combatant, hit bool) *ValidationResult {
	profile := acv.getOrCreateProfile(source.ID)
	
	// Update hit statistics
	profile.Metadata["total_hits"] = profile.Metadata["total_hits"].(int) + 1
	if hit {
		profile.Metadata["successful_hits"] = profile.Metadata["successful_hits"].(int) + 1
	}
	
	// Calculate actual hit rate
	totalHits := profile.Metadata["total_hits"].(int)
	successfulHits := profile.Metadata["successful_hits"].(int)
	actualHitRate := float64(successfulHits) / float64(totalHits)
	
	// Expected hit rate based on stats
	expectedHitRate := source.Stats.HitChance
	if expectedHitRate == 0 {
		expectedHitRate = 0.95
	}
	
	// Check if actual hit rate is abnormally high
	if actualHitRate > acv.config.MaxHitRate && totalHits > 20 {
		return acv.createViolationResult("hit_rate_hack", "medium", map[string]interface{}{
			"actual_hit_rate":   actualHitRate,
			"expected_hit_rate": expectedHitRate,
			"max_allowed":       acv.config.MaxHitRate,
			"total_hits":        totalHits,
		})
	}
	
	return &ValidationResult{Valid: true}
}

// ValidateCriticalRate validates critical hit rate
func (acv *AntiCheatValidator) ValidateCriticalRate(ctx context.Context, source *Combatant, isCrit bool) *ValidationResult {
	profile := acv.getOrCreateProfile(source.ID)
	
	// Update critical statistics
	profile.Metadata["total_attacks"] = profile.Metadata["total_attacks"].(int) + 1
	if isCrit {
		profile.Metadata["critical_hits"] = profile.Metadata["critical_hits"].(int) + 1
	}
	
	// Calculate actual critical rate
	totalAttacks := profile.Metadata["total_attacks"].(int)
	criticalHits := profile.Metadata["critical_hits"].(int)
	actualCritRate := float64(criticalHits) / float64(totalAttacks)
	
	// Expected critical rate based on stats
	expectedCritRate := source.Stats.CritChance
	if expectedCritRate == 0 {
		expectedCritRate = 0.05
	}
	
	// Check if actual crit rate is abnormally high
	if actualCritRate > acv.config.MaxCriticalRate && totalAttacks > 20 {
		return acv.createViolationResult("crit_rate_hack", "medium", map[string]interface{}{
			"actual_crit_rate":   actualCritRate,
			"expected_crit_rate": expectedCritRate,
			"max_allowed":        acv.config.MaxCriticalRate,
			"total_attacks":      totalAttacks,
		})
	}
	
	return &ValidationResult{Valid: true}
}

// ValidateAbilityCooldown validates ability cooldowns
func (acv *AntiCheatValidator) ValidateAbilityCooldown(ctx context.Context, playerID, abilityID string) *ValidationResult {
	profile := acv.getOrCreateProfile(playerID)
	
	// Get last use of this ability
	lastUseKey := fmt.Sprintf("ability_last_use:%s:%s", playerID, abilityID)
	lastUseStr, err := acv.redisClient.Get(ctx, lastUseKey).Result()
	
	if err == nil {
		var lastUseTime time.Time
		json.Unmarshal([]byte(lastUseStr), &lastUseTime)
		
		cooldown, exists := acv.config.AbilityCooldowns[abilityID]
		if !exists {
			cooldown = acv.config.MinActionCooldown
		}
		
		timeSince := time.Since(lastUseTime).Milliseconds()
		if timeSince < cooldown {
			return acv.createViolationResult("cooldown_hack", "medium", map[string]interface{}{
				"ability_id":    abilityID,
				"time_since_ms": timeSince,
				"cooldown_ms":   cooldown,
			})
		}
	}
	
	// Update last use time
	lastUseJSON, _ := json.Marshal(time.Now())
	acv.redisClient.Set(ctx, lastUseKey, lastUseJSON, 1*time.Hour)
	
	return &ValidationResult{Valid: true}
}

// GetPlayerCheatScore returns the cheat suspicion score for a player
func (acv *AntiCheatValidator) GetPlayerCheatScore(playerID string) float64 {
	profile := acv.getOrCreateProfile(playerID)
	return profile.CheatScore
}

// GetPlayerSuspicionLevel returns the suspicion level for a player
func (acv *AntiCheatValidator) GetPlayerSuspicionLevel(playerID string) string {
	profile := acv.getOrCreateProfile(playerID)
	return profile.SuspicionLevel
}

// FlagPlayer manually flags a player for cheating
func (acv *AntiCheatValidator) FlagPlayer(ctx context.Context, playerID, reason string, severity string) error {
	profile := acv.getOrCreateProfile(playerID)
	profile.Flagged = true
	profile.SuspicionLevel = severity
	
	alert := &CheatAlert{
		ID:            generateAlertID(),
		PlayerID:      playerID,
		ViolationType: "manual_flag",
		Severity:      severity,
		Details: map[string]interface{}{
			"reason": reason,
		},
		Timestamp: time.Now(),
	}
	
	acv.alertChan <- alert
	acv.storeAlert(ctx, alert)
	
	return nil
}

// ========== PRIVATE HELPER METHODS ==========

// getOrCreateProfile gets an existing profile or creates a new one
func (acv *AntiCheatValidator) getOrCreateProfile(playerID string) *PlayerBehaviorProfile {
	acv.mu.Lock()
	defer acv.mu.Unlock()
	
	if profile, exists := acv.playerStats[playerID]; exists {
		return profile
	}
	
	profile := &PlayerBehaviorProfile{
		PlayerID:       playerID,
		DamageHistory:  make([]*DamageRecord, 0, 100),
		ActionHistory:  make([]*ActionRecord, 0, 100),
		ViolationCount: 0,
		Flagged:        false,
		CheatScore:     0,
		SuspicionLevel: "low",
		Metadata: map[string]interface{}{
			"total_hits":        0,
			"successful_hits":   0,
			"total_attacks":     0,
			"critical_hits":     0,
			"total_damage":      0,
		},
	}
	
	acv.playerStats[playerID] = profile
	return profile
}

// addDamageRecord adds a damage record to the player's history
func (acv *AntiCheatValidator) addDamageRecord(playerID string, record *DamageRecord) {
	acv.mu.Lock()
	defer acv.mu.Unlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return
	}
	
	profile.DamageHistory = append(profile.DamageHistory, record)
	
	// Keep only last 100 records
	if len(profile.DamageHistory) > 100 {
		profile.DamageHistory = profile.DamageHistory[1:]
	}
	
	// Update total damage
	profile.Metadata["total_damage"] = profile.Metadata["total_damage"].(int) + record.Damage
}

// addActionRecord adds an action record to the player's history
func (acv *AntiCheatValidator) addActionRecord(playerID string, record *ActionRecord) {
	acv.mu.Lock()
	defer acv.mu.Unlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return
	}
	
	profile.ActionHistory = append(profile.ActionHistory, record)
	
	// Keep only last 100 records
	if len(profile.ActionHistory) > 100 {
		profile.ActionHistory = profile.ActionHistory[1:]
	}
}

// getLastAction gets the last action of a specific type
func (acv *AntiCheatValidator) getLastAction(playerID, actionType string) *ActionRecord {
	acv.mu.RLock()
	defer acv.mu.RUnlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return nil
	}
	
	for i := len(profile.ActionHistory) - 1; i >= 0; i-- {
		if profile.ActionHistory[i].ActionType == actionType {
			return profile.ActionHistory[i]
		}
	}
	
	return nil
}

// calculateExpectedDamage calculates expected damage based on stats
func (acv *AntiCheatValidator) calculateExpectedDamage(source, target *Combatant, abilityID string) int {
	// Base damage calculation
	attackPower := source.Stats.Strength * 2
	defense := target.Stats.Defense
	
	baseDamage := attackPower - defense
	if baseDamage < 1 {
		baseDamage = 1
	}
	
	// Apply damage variance
	minDamage := int(float64(baseDamage) * 0.8)
	maxDamage := int(float64(baseDamage) * 1.2)
	
	return (minDamage + maxDamage) / 2
}

// calculateCurrentDPS calculates current DPS based on recent damage
func (acv *AntiCheatValidator) calculateCurrentDPS(playerID string) int {
	acv.mu.RLock()
	defer acv.mu.RUnlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return 0
	}
	
	// Calculate DPS over last 5 seconds
	windowStart := time.Now().Add(-5 * time.Second)
	totalDamage := 0
	
	for _, record := range profile.DamageHistory {
		if record.Timestamp.After(windowStart) {
			totalDamage += record.Damage
		}
	}
	
	return totalDamage / 5
}

// calculateAttackSpeed calculates current attack speed
func (acv *AntiCheatValidator) calculateAttackSpeed(playerID string) float64 {
	acv.mu.RLock()
	defer acv.mu.RUnlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return 0
	}
	
	// Calculate attacks per second over last 10 seconds
	windowStart := time.Now().Add(-10 * time.Second)
	attackCount := 0
	
	for _, record := range profile.ActionHistory {
		if record.ActionType == "attack" && record.Timestamp.After(windowStart) {
			attackCount++
		}
	}
	
	return float64(attackCount) / 10
}

// updateProfileStats updates player behavior statistics
func (acv *AntiCheatValidator) updateProfileStats(playerID string) {
	acv.mu.Lock()
	defer acv.mu.Unlock()
	
	profile, exists := acv.playerStats[playerID]
	if !exists {
		return
	}
	
	// Calculate average damage
	totalDamage := profile.Metadata["total_damage"].(int)
	if len(profile.DamageHistory) > 0 {
		profile.AverageDamage = float64(totalDamage) / float64(len(profile.DamageHistory))
	}
	
	// Calculate cheat score based on various factors
	cheatScore := 0.0
	
	// Check for damage anomalies
	damageAnomalies := 0
	for _, record := range profile.DamageHistory {
		if math.Abs(record.Deviation) > acv.config.DamageVarianceTolerance {
			damageAnomalies++
		}
	}
	if len(profile.DamageHistory) > 0 {
		anomalyRate := float64(damageAnomalies) / float64(len(profile.DamageHistory))
		cheatScore += anomalyRate * 50
	}
	
	// Check for speed anomalies
	attackSpeed := acv.calculateAttackSpeed(playerID)
	if attackSpeed > acv.config.MaxAttackSpeed {
		cheatScore += 30
	}
	
	// Check hit rate
	totalHits := profile.Metadata["total_hits"].(int)
	successfulHits := profile.Metadata["successful_hits"].(int)
	if totalHits > 0 {
		hitRate := float64(successfulHits) / float64(totalHits)
		if hitRate > acv.config.MaxHitRate {
			cheatScore += 20
		}
	}
	
	profile.CheatScore = cheatScore
	
	// Determine suspicion level
	if cheatScore >= 80 {
		profile.SuspicionLevel = "critical"
	} else if cheatScore >= 60 {
		profile.SuspicionLevel = "high"
	} else if cheatScore >= 30 {
		profile.SuspicionLevel = "medium"
	} else {
		profile.SuspicionLevel = "low"
	}
}

// createViolationResult creates a validation result for a violation
func (acv *AntiCheatValidator) createViolationResult(violationType, severity string, details map[string]interface{}) *ValidationResult {
	alert := &CheatAlert{
		ID:            generateAlertID(),
		ViolationType: violationType,
		Severity:      severity,
		Details:       details,
		Timestamp:     time.Now(),
	}
	
	return &ValidationResult{
		Valid:  false,
		Reason: violationType,
		Alert:  alert,
	}
}

// storeAlert stores an alert in Redis
func (acv *AntiCheatValidator) storeAlert(ctx context.Context, alert *CheatAlert) {
	alertKey := fmt.Sprintf("cheat_alert:%s:%d", alert.PlayerID, alert.Timestamp.Unix())
	alertJSON, _ := json.Marshal(alert)
	acv.redisClient.Set(ctx, alertKey, alertJSON, 7*24*time.Hour)
	
	// Add to player's alert list
	playerAlertsKey := fmt.Sprintf("player_alerts:%s", alert.PlayerID)
	acv.redisClient.LPush(ctx, playerAlertsKey, alertJSON)
	acv.redisClient.LTrim(ctx, playerAlertsKey, 0, 99)
	
	// Publish alert
	acv.redisClient.Publish(ctx, "anti_cheat:alert", alertJSON)
}

// generateAlertID generates a unique alert ID
func generateAlertID() string {
	return fmt.Sprintf("alert_%d_%s", time.Now().UnixNano(), randomString(8))
}