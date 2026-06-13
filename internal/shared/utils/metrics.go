// internal/shared/utils/metrics.go
package utils

import (
	"fmt"
	"runtime"
	"sync"
	"time"
)

// MetricsCollector manages all metrics collection for the game server
type MetricsCollector struct {
	mu                 sync.RWMutex
	startTime          time.Time
	
	// Server metrics
	serverMetrics      *ServerMetrics
	
	// Player metrics
	playerMetrics      *PlayerMetrics
	
	// Combat metrics
	combatMetrics      *CombatMetrics
	
	// Network metrics
	networkMetrics     *NetworkMetrics
	
	// Database metrics
	databaseMetrics    *DatabaseMetrics
	
	// Cache metrics
	cacheMetrics       *CacheMetrics
	
	// Business metrics
	businessMetrics    *BusinessMetrics
	
	// Custom metrics
	customMetrics      map[string]*CustomMetric
	
	// Metric handlers
	handlers           []MetricHandler
}

// ServerMetrics tracks server performance
type ServerMetrics struct {
	// System metrics
	CPUUsage        float64   `json:"cpu_usage"`
	MemoryUsage     float64   `json:"memory_usage"`
	Goroutines      int       `json:"goroutines"`
	Uptime          int64     `json:"uptime"` // seconds
	
	// Request metrics
	TotalRequests   int64     `json:"total_requests"`
	RequestsPerSec  float64   `json:"requests_per_sec"`
	AvgResponseTime float64   `json:"avg_response_time_ms"`
	
	// Error metrics
	TotalErrors     int64     `json:"total_errors"`
	ErrorRate       float64   `json:"error_rate"`
	
	// Connection metrics
	ActiveConnections int64   `json:"active_connections"`
	TotalConnections  int64   `json:"total_connections"`
}

// PlayerMetrics tracks player-related metrics
type PlayerMetrics struct {
	TotalPlayers      int64     `json:"total_players"`
	OnlinePlayers     int64     `json:"online_players"`
	NewPlayersToday   int64     `json:"new_players_today"`
	NewPlayersWeek    int64     `json:"new_players_week"`
	NewPlayersMonth   int64     `json:"new_players_month"`
	
	// Player activity
	ActivePlayers1h   int64     `json:"active_players_1h"`
	ActivePlayers24h  int64     `json:"active_players_24h"`
	ActivePlayers7d   int64     `json:"active_players_7d"`
	
	// Player distribution
	PlayersByLevel    map[int]int64 `json:"players_by_level"`
	PlayersByClass    map[string]int64 `json:"players_by_class"`
	PlayersByZone     map[string]int64 `json:"players_by_zone"`
	
	// Player retention
	RetentionDay1     float64   `json:"retention_day_1"`
	RetentionDay7     float64   `json:"retention_day_7"`
	RetentionDay30    float64   `json:"retention_day_30"`
}

// CombatMetrics tracks combat-related metrics
type CombatMetrics struct {
	TotalAttacks      int64     `json:"total_attacks"`
	TotalDamage       int64     `json:"total_damage"`
	TotalHealing      int64     `json:"total_healing"`
	TotalKills        int64     `json:"total_kills"`
	TotalDeaths       int64     `json:"total_deaths"`
	
	// DPS metrics
	AverageDPS        float64   `json:"average_dps"`
	PeakDPS           int64     `json:"peak_dps"`
	
	// Critical metrics
	CriticalHits      int64     `json:"critical_hits"`
	CriticalRate      float64   `json:"critical_rate"`
	
	// Combat duration
	AverageCombatTime float64   `json:"average_combat_time_ms"`
	
	// PvP vs PvE
	PvPCombatCount    int64     `json:"pvp_combat_count"`
	PvECombatCount    int64     `json:"pve_combat_count"`
}

// NetworkMetrics tracks network performance
type NetworkMetrics struct {
	// Message metrics
	MessagesSent      int64     `json:"messages_sent"`
	MessagesReceived  int64     `json:"messages_received"`
	BytesSent         int64     `json:"bytes_sent"`
	BytesReceived     int64     `json:"bytes_received"`
	
	// Message rate
	MessagesPerSec    float64   `json:"messages_per_sec"`
	BytesPerSec       float64   `json:"bytes_per_sec"`
	
	// Latency metrics
	AverageLatency    float64   `json:"average_latency_ms"`
	P99Latency        float64   `json:"p99_latency_ms"`
	
	// WebSocket metrics
	WebSocketConnections int64 `json:"websocket_connections"`
	WebSocketErrors     int64   `json:"websocket_errors"`
	
	// Protocol metrics
	UnknownMessages   int64     `json:"unknown_messages"`
	InvalidMessages   int64     `json:"invalid_messages"`
}

// DatabaseMetrics tracks database performance
type DatabaseMetrics struct {
	// Query metrics
	TotalQueries      int64     `json:"total_queries"`
	TotalExecutions   int64     `json:"total_executions"`
	
	// Performance
	AverageQueryTime  float64   `json:"average_query_time_ms"`
	SlowQueries       int64     `json:"slow_queries"`
	SlowQueryThreshold int64    `json:"slow_query_threshold_ms"`
	
	// Connection pool
	ActiveConnections int       `json:"active_connections"`
	IdleConnections   int       `json:"idle_connections"`
	MaxConnections    int       `json:"max_connections"`
	
	// Error metrics
	QueryErrors       int64     `json:"query_errors"`
	ConnectionErrors  int64     `json:"connection_errors"`
	
	// Transaction metrics
	TotalTransactions int64     `json:"total_transactions"`
	CommittedTransactions int64 `json:"committed_transactions"`
	RolledBackTransactions int64 `json:"rolled_back_transactions"`
}

// CacheMetrics tracks cache performance
type CacheMetrics struct {
	// Hit/Miss metrics
	Hits              int64     `json:"hits"`
	Misses            int64     `json:"misses"`
	HitRate           float64   `json:"hit_rate"`
	
	// Operation metrics
	Gets              int64     `json:"gets"`
	Sets              int64     `json:"sets"`
	Deletes           int64     `json:"deletes"`
	
	// Performance
	AverageGetTime    float64   `json:"average_get_time_ms"`
	AverageSetTime    float64   `json:"average_set_time_ms"`
	
	// Memory usage
	MemoryUsage       int64     `json:"memory_usage_bytes"`
	TotalKeys         int64     `json:"total_keys"`
	EvictedKeys       int64     `json:"evicted_keys"`
	
	// Local cache metrics
	LocalHits         int64     `json:"local_hits"`
	LocalMisses       int64     `json:"local_misses"`
	LocalSize         int64     `json:"local_size"`
}

// BusinessMetrics tracks game business metrics
type BusinessMetrics struct {
	// Economy metrics
	TotalGold         int64     `json:"total_gold"`
	TotalGems         int64     `json:"total_gems"`
	GoldInCirculation int64     `json:"gold_in_circulation"`
	
	// Shop metrics
	TotalPurchases    int64     `json:"total_purchases"`
	TotalSales        int64     `json:"total_sales"`
	AveragePurchaseValue float64 `json:"average_purchase_value"`
	MostBoughtItem    string    `json:"most_bought_item"`
	
	// Guild metrics
	TotalGuilds       int64     `json:"total_guilds"`
	AverageGuildSize  float64   `json:"average_guild_size"`
	ActiveGuilds      int64     `json:"active_guilds"`
	
	// Party metrics
	TotalParties      int64     `json:"total_parties"`
	AveragePartySize  float64   `json:"average_party_size"`
	
	// Quest metrics
	QuestsCompleted   int64     `json:"quests_completed"`
	QuestsAbandoned   int64     `json:"quests_abandoned"`
	QuestsFailed      int64     `json:"quests_failed"`
	
	// Achievement metrics
	AchievementsUnlocked int64 `json:"achievements_unlocked"`
	TotalAchievementPoints int64 `json:"total_achievement_points"`
}

// CustomMetric represents a custom application metric
type CustomMetric struct {
	Name        string                 `json:"name"`
	Type        string                 `json:"type"` // counter, gauge, histogram
	Value       float64                `json:"value"`
	Labels      map[string]string      `json:"labels"`
	Timestamp   time.Time              `json:"timestamp"`
	Unit        string                 `json:"unit,omitempty"`
	Description string                 `json:"description,omitempty"`
}

// MetricHandler defines an interface for exporting metrics
type MetricHandler interface {
	Export(metrics *MetricsCollector) error
}

// NewMetricsCollector creates a new metrics collector
func NewMetricsCollector() *MetricsCollector {
	now := time.Now()
	
	return &MetricsCollector{
		startTime: now,
		serverMetrics: &ServerMetrics{
			PlayersByLevel: make(map[int]int64),
			PlayersByClass: make(map[string]int64),
			PlayersByZone:  make(map[string]int64),
		},
		playerMetrics: &PlayerMetrics{
			PlayersByLevel: make(map[int]int64),
			PlayersByClass: make(map[string]int64),
			PlayersByZone:  make(map[string]int64),
		},
		combatMetrics:   &CombatMetrics{},
		networkMetrics:  &NetworkMetrics{},
		databaseMetrics: &DatabaseMetrics{
			SlowQueryThreshold: 100, // 100ms threshold
		},
		cacheMetrics:    &CacheMetrics{},
		businessMetrics: &BusinessMetrics{},
		customMetrics:   make(map[string]*CustomMetric),
		handlers:        make([]MetricHandler, 0),
	}
}

// ========== SERVER METRICS ==========

// UpdateServerMetrics updates system-level metrics
func (m *MetricsCollector) UpdateServerMetrics() {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	// Update uptime
	m.serverMetrics.Uptime = int64(time.Since(m.startTime).Seconds())
	
	// Update goroutine count
	m.serverMetrics.Goroutines = runtime.NumGoroutine()
	
	// Update memory stats
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	m.serverMetrics.MemoryUsage = float64(memStats.Alloc) / 1024 / 1024 // MB
	
	// Update CPU usage (approximate)
	m.serverMetrics.CPUUsage = float64(memStats.TotalAlloc-memStats.Alloc) / 1024 / 1024
}

// IncrementTotalRequests increments the total request counter
func (m *MetricsCollector) IncrementTotalRequests() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverMetrics.TotalRequests++
}

// IncrementTotalErrors increments the total error counter
func (m *MetricsCollector) IncrementTotalErrors() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverMetrics.TotalErrors++
}

// UpdateResponseTime updates the average response time
func (m *MetricsCollector) UpdateResponseTime(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	// Exponential moving average
	alpha := 0.1
	m.serverMetrics.AvgResponseTime = alpha*float64(duration.Milliseconds()) + (1-alpha)*m.serverMetrics.AvgResponseTime
}

// IncrementActiveConnections increments the active connection count
func (m *MetricsCollector) IncrementActiveConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverMetrics.ActiveConnections++
	m.serverMetrics.TotalConnections++
}

// DecrementActiveConnections decrements the active connection count
func (m *MetricsCollector) DecrementActiveConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.serverMetrics.ActiveConnections--
}

// ========== PLAYER METRICS ==========

// AddPlayer adds a new player to metrics
func (m *MetricsCollector) AddPlayer(playerClass string, level int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.playerMetrics.TotalPlayers++
	m.playerMetrics.NewPlayersToday++
	m.playerMetrics.PlayersByClass[playerClass]++
}

// RemovePlayer removes a player from metrics
func (m *MetricsCollector) RemovePlayer(playerClass string, level int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.playerMetrics.TotalPlayers--
	if m.playerMetrics.PlayersByClass[playerClass] > 0 {
		m.playerMetrics.PlayersByClass[playerClass]--
	}
}

// SetOnlinePlayers sets the number of online players
func (m *MetricsCollector) SetOnlinePlayers(count int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playerMetrics.OnlinePlayers = count
}

// AddPlayerToZone adds a player to a zone
func (m *MetricsCollector) AddPlayerToZone(zoneID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playerMetrics.PlayersByZone[zoneID]++
}

// RemovePlayerFromZone removes a player from a zone
func (m *MetricsCollector) RemovePlayerFromZone(zoneID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.playerMetrics.PlayersByZone[zoneID] > 0 {
		m.playerMetrics.PlayersByZone[zoneID]--
	}
}

// UpdatePlayerLevel updates player level distribution
func (m *MetricsCollector) UpdatePlayerLevel(oldLevel, newLevel int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	if oldLevel > 0 {
		m.playerMetrics.PlayersByLevel[oldLevel]--
	}
	m.playerMetrics.PlayersByLevel[newLevel]++
}

// ========== COMBAT METRICS ==========

// RecordAttack records an attack event
func (m *MetricsCollector) RecordAttack(damage int, isCrit bool, combatType string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.combatMetrics.TotalAttacks++
	m.combatMetrics.TotalDamage += int64(damage)
	
	if isCrit {
		m.combatMetrics.CriticalHits++
	}
	
	if combatType == "pvp" {
		m.combatMetrics.PvPCombatCount++
	} else {
		m.combatMetrics.PvECombatCount++
	}
	
	// Update critical rate
	if m.combatMetrics.TotalAttacks > 0 {
		m.combatMetrics.CriticalRate = float64(m.combatMetrics.CriticalHits) / float64(m.combatMetrics.TotalAttacks)
	}
}

// RecordHealing records a healing event
func (m *MetricsCollector) RecordHealing(amount int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.combatMetrics.TotalHealing += int64(amount)
}

// RecordKill records a kill event
func (m *MetricsCollector) RecordKill() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.combatMetrics.TotalKills++
}

// RecordDeath records a death event
func (m *MetricsCollector) RecordDeath() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.combatMetrics.TotalDeaths++
}

// RecordCombatDuration records the duration of a combat
func (m *MetricsCollector) RecordCombatDuration(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	alpha := 0.1
	m.combatMetrics.AverageCombatTime = alpha*float64(duration.Milliseconds()) + (1-alpha)*m.combatMetrics.AverageCombatTime
}

// UpdateDPS updates the DPS metrics
func (m *MetricsCollector) UpdateDPS(dps int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	if dps > m.combatMetrics.PeakDPS {
		m.combatMetrics.PeakDPS = dps
	}
	
	alpha := 0.1
	m.combatMetrics.AverageDPS = alpha*float64(dps) + (1-alpha)*m.combatMetrics.AverageDPS
}

// ========== NETWORK METRICS ==========

// RecordMessageSent records a sent message
func (m *MetricsCollector) RecordMessageSent(size int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.networkMetrics.MessagesSent++
	m.networkMetrics.BytesSent += int64(size)
}

// RecordMessageReceived records a received message
func (m *MetricsCollector) RecordMessageReceived(size int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.networkMetrics.MessagesReceived++
	m.networkMetrics.BytesReceived += int64(size)
}

// RecordLatency records message latency
func (m *MetricsCollector) RecordLatency(latency time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	alpha := 0.1
	m.networkMetrics.AverageLatency = alpha*float64(latency.Milliseconds()) + (1-alpha)*m.networkMetrics.AverageLatency
}

// RecordP99Latency records P99 latency
func (m *MetricsCollector) RecordP99Latency(latency time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.P99Latency = float64(latency.Milliseconds())
}

// IncrementWebSocketConnections increments WebSocket connection count
func (m *MetricsCollector) IncrementWebSocketConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.WebSocketConnections++
}

// DecrementWebSocketConnections decrements WebSocket connection count
func (m *MetricsCollector) DecrementWebSocketConnections() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.WebSocketConnections--
}

// RecordWebSocketError records a WebSocket error
func (m *MetricsCollector) RecordWebSocketError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.WebSocketErrors++
}

// RecordUnknownMessage records an unknown message type
func (m *MetricsCollector) RecordUnknownMessage() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.UnknownMessages++
}

// RecordInvalidMessage records an invalid message
func (m *MetricsCollector) RecordInvalidMessage() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.networkMetrics.InvalidMessages++
}

// ========== DATABASE METRICS ==========

// RecordQuery records a database query
func (m *MetricsCollector) RecordQuery(duration time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.databaseMetrics.TotalQueries++
	
	// Update average query time
	alpha := 0.1
	m.databaseMetrics.AverageQueryTime = alpha*float64(duration.Milliseconds()) + (1-alpha)*m.databaseMetrics.AverageQueryTime
	
	// Check for slow query
	if duration.Milliseconds() > m.databaseMetrics.SlowQueryThreshold {
		m.databaseMetrics.SlowQueries++
	}
	
	if err != nil {
		m.databaseMetrics.QueryErrors++
	}
}

// RecordExecution records a database execution (INSERT, UPDATE, DELETE)
func (m *MetricsCollector) RecordExecution(duration time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.databaseMetrics.TotalExecutions++
	
	if err != nil {
		m.databaseMetrics.QueryErrors++
	}
}

// UpdateDatabaseConnections updates database connection pool stats
func (m *MetricsCollector) UpdateDatabaseConnections(active, idle, max int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.databaseMetrics.ActiveConnections = active
	m.databaseMetrics.IdleConnections = idle
	m.databaseMetrics.MaxConnections = max
}

// RecordTransaction records a database transaction
func (m *MetricsCollector) RecordTransaction(committed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.databaseMetrics.TotalTransactions++
	if committed {
		m.databaseMetrics.CommittedTransactions++
	} else {
		m.databaseMetrics.RolledBackTransactions++
	}
}

// RecordConnectionError records a database connection error
func (m *MetricsCollector) RecordConnectionError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.databaseMetrics.ConnectionErrors++
}

// ========== CACHE METRICS ==========

// RecordCacheHit records a cache hit
func (m *MetricsCollector) RecordCacheHit(isLocal bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.cacheMetrics.Hits++
	if isLocal {
		m.cacheMetrics.LocalHits++
	}
}

// RecordCacheMiss records a cache miss
func (m *MetricsCollector) RecordCacheMiss(isLocal bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.cacheMetrics.Misses++
	if isLocal {
		m.cacheMetrics.LocalMisses++
	}
}

// RecordCacheGet records a cache get operation
func (m *MetricsCollector) RecordCacheGet(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.cacheMetrics.Gets++
	alpha := 0.1
	m.cacheMetrics.AverageGetTime = alpha*float64(duration.Milliseconds()) + (1-alpha)*m.cacheMetrics.AverageGetTime
}

// RecordCacheSet records a cache set operation
func (m *MetricsCollector) RecordCacheSet(duration time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.cacheMetrics.Sets++
	alpha := 0.1
	m.cacheMetrics.AverageSetTime = alpha*float64(duration.Milliseconds()) + (1-alpha)*m.cacheMetrics.AverageSetTime
}

// RecordCacheDelete records a cache delete operation
func (m *MetricsCollector) RecordCacheDelete() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cacheMetrics.Deletes++
}

// UpdateCacheSize updates cache size metrics
func (m *MetricsCollector) UpdateCacheSize(totalKeys, evictedKeys int64, memoryUsage int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.cacheMetrics.TotalKeys = totalKeys
	m.cacheMetrics.EvictedKeys = evictedKeys
	m.cacheMetrics.MemoryUsage = memoryUsage
}

// UpdateCacheHitRate updates the cache hit rate
func (m *MetricsCollector) UpdateCacheHitRate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	total := m.cacheMetrics.Hits + m.cacheMetrics.Misses
	if total > 0 {
		m.cacheMetrics.HitRate = float64(m.cacheMetrics.Hits) / float64(total)
	}
}

// ========== BUSINESS METRICS ==========

// RecordPurchase records a shop purchase
func (m *MetricsCollector) RecordPurchase(amount int, itemID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.TotalPurchases++
	m.businessMetrics.TotalGold -= int64(amount)
	
	alpha := 0.1
	m.businessMetrics.AveragePurchaseValue = alpha*float64(amount) + (1-alpha)*m.businessMetrics.AveragePurchaseValue
	
	// Track most bought item (simplified)
	if m.businessMetrics.MostBoughtItem == "" {
		m.businessMetrics.MostBoughtItem = itemID
	}
}

// RecordSale records a shop sale
func (m *MetricsCollector) RecordSale(amount int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.TotalSales++
	m.businessMetrics.TotalGold += int64(amount)
}

// UpdateGoldSupply updates gold supply metrics
func (m *MetricsCollector) UpdateGoldSupply(totalGold, inCirculation int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.TotalGold = totalGold
	m.businessMetrics.GoldInCirculation = inCirculation
}

// AddGuild adds a guild to metrics
func (m *MetricsCollector) AddGuild(memberCount int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.TotalGuilds++
	
	// Update average guild size
	alpha := 0.1
	m.businessMetrics.AverageGuildSize = alpha*float64(memberCount) + (1-alpha)*m.businessMetrics.AverageGuildSize
}

// RemoveGuild removes a guild from metrics
func (m *MetricsCollector) RemoveGuild() {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.TotalGuilds--
}

// RecordQuestCompletion records a quest completion
func (m *MetricsCollector) RecordQuestCompletion() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.businessMetrics.QuestsCompleted++
}

// RecordQuestAbandonment records a quest abandonment
func (m *MetricsCollector) RecordQuestAbandonment() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.businessMetrics.QuestsAbandoned++
}

// RecordQuestFailure records a quest failure
func (m *MetricsCollector) RecordQuestFailure() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.businessMetrics.QuestsFailed++
}

// RecordAchievement records an achievement unlock
func (m *MetricsCollector) RecordAchievement(points int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.businessMetrics.AchievementsUnlocked++
	m.businessMetrics.TotalAchievementPoints += int64(points)
}

// ========== CUSTOM METRICS ==========

// SetCustomMetric sets a custom metric value
func (m *MetricsCollector) SetCustomMetric(name, metricType, value float64, labels map[string]string, unit, description string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.customMetrics[name] = &CustomMetric{
		Name:        name,
		Type:        metricType,
		Value:       value,
		Labels:      labels,
		Timestamp:   time.Now(),
		Unit:        unit,
		Description: description,
	}
}

// IncrementCustomMetric increments a custom counter metric
func (m *MetricsCollector) IncrementCustomMetric(name string, delta float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	if metric, exists := m.customMetrics[name]; exists {
		metric.Value += delta
		metric.Timestamp = time.Now()
	} else {
		m.customMetrics[name] = &CustomMetric{
			Name:      name,
			Type:      "counter",
			Value:     delta,
			Timestamp: time.Now(),
		}
	}
}

// GetCustomMetric returns a custom metric value
func (m *MetricsCollector) GetCustomMetric(name string) (*CustomMetric, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	metric, exists := m.customMetrics[name]
	return metric, exists
}

// ========== METRIC RETRIEVAL ==========

// GetServerMetrics returns a copy of server metrics
func (m *MetricsCollector) GetServerMetrics() ServerMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	// Update request rate
	if m.serverMetrics.TotalRequests > 0 {
		uptime := float64(m.serverMetrics.Uptime)
		if uptime > 0 {
			m.serverMetrics.RequestsPerSec = float64(m.serverMetrics.TotalRequests) / uptime
			m.serverMetrics.ErrorRate = float64(m.serverMetrics.TotalErrors) / float64(m.serverMetrics.TotalRequests)
		}
	}
	
	return *m.serverMetrics
}

// GetPlayerMetrics returns a copy of player metrics
func (m *MetricsCollector) GetPlayerMetrics() PlayerMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return *m.playerMetrics
}

// GetCombatMetrics returns a copy of combat metrics
func (m *MetricsCollector) GetCombatMetrics() CombatMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return *m.combatMetrics
}

// GetNetworkMetrics returns a copy of network metrics
func (m *MetricsCollector) GetNetworkMetrics() NetworkMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	// Update rate metrics
	uptime := float64(m.serverMetrics.Uptime)
	if uptime > 0 {
		m.networkMetrics.MessagesPerSec = float64(m.networkMetrics.MessagesSent+m.networkMetrics.MessagesReceived) / uptime
		m.networkMetrics.BytesPerSec = float64(m.networkMetrics.BytesSent+m.networkMetrics.BytesReceived) / uptime
	}
	
	return *m.networkMetrics
}

// GetDatabaseMetrics returns a copy of database metrics
func (m *MetricsCollector) GetDatabaseMetrics() DatabaseMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return *m.databaseMetrics
}

// GetCacheMetrics returns a copy of cache metrics
func (m *MetricsCollector) GetCacheMetrics() CacheMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	// Update hit rate
	total := m.cacheMetrics.Hits + m.cacheMetrics.Misses
	if total > 0 {
		m.cacheMetrics.HitRate = float64(m.cacheMetrics.Hits) / float64(total)
	}
	
	return *m.cacheMetrics
}

// GetBusinessMetrics returns a copy of business metrics
func (m *MetricsCollector) GetBusinessMetrics() BusinessMetrics {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return *m.businessMetrics
}

// GetAllMetrics returns all metrics as a single map
func (m *MetricsCollector) GetAllMetrics() map[string]interface{} {
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	return map[string]interface{}{
		"server":      m.serverMetrics,
		"player":      m.playerMetrics,
		"combat":      m.combatMetrics,
		"network":     m.networkMetrics,
		"database":    m.databaseMetrics,
		"cache":       m.cacheMetrics,
		"business":    m.businessMetrics,
		"custom":      m.customMetrics,
		"timestamp":   time.Now().Unix(),
	}
}

// ========== METRIC HANDLERS ==========

// RegisterHandler registers a metric handler for export
func (m *MetricsCollector) RegisterHandler(handler MetricHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers = append(m.handlers, handler)
}

// ExportMetrics exports metrics to all registered handlers
func (m *MetricsCollector) ExportMetrics() error {
	m.mu.RLock()
	handlers := make([]MetricHandler, len(m.handlers))
	copy(handlers, m.handlers)
	m.mu.RUnlock()
	
	for _, handler := range handlers {
		if err := handler.Export(m); err != nil {
			return err
		}
	}
	
	return nil
}

// ========== PROMETHEUS HANDLER ==========

// PrometheusHandler exports metrics in Prometheus format
type PrometheusHandler struct {
	namespace string
	subsystem string
}

// NewPrometheusHandler creates a new Prometheus metrics handler
func NewPrometheusHandler(namespace, subsystem string) *PrometheusHandler {
	return &PrometheusHandler{
		namespace: namespace,
		subsystem: subsystem,
	}
}

// Export implements the MetricHandler interface
func (p *PrometheusHandler) Export(metrics *MetricsCollector) error {
	// This would format metrics for Prometheus
	// Implementation depends on prometheus client library
	return nil
}

// ========== METRIC RESET ==========

// Reset resets all metrics (useful for testing)
func (m *MetricsCollector) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.startTime = time.Now()
	m.serverMetrics = &ServerMetrics{
		PlayersByLevel: make(map[int]int64),
		PlayersByClass: make(map[string]int64),
		PlayersByZone:  make(map[string]int64),
	}
	m.playerMetrics = &PlayerMetrics{
		PlayersByLevel: make(map[int]int64),
		PlayersByClass: make(map[string]int64),
		PlayersByZone:  make(map[string]int64),
	}
	m.combatMetrics = &CombatMetrics{}
	m.networkMetrics = &NetworkMetrics{}
	m.databaseMetrics = &DatabaseMetrics{
		SlowQueryThreshold: 100,
	}
	m.cacheMetrics = &CacheMetrics{}
	m.businessMetrics = &BusinessMetrics{}
	m.customMetrics = make(map[string]*CustomMetric)
}