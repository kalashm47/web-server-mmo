// cmd/combat-service/main.go
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"math/rand"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
)

type CombatStats struct {
	Attack  int `json:"attack"`
	Defense int `json:"defense"`
	Speed   int `json:"speed"`
	Crit    int `json:"crit"`
}

type CombatEvent struct {
	AttackerID string `json:"attacker_id"`
	TargetID   string `json:"target_id"`
	Damage     int    `json:"damage"`
	IsCrit     bool   `json:"is_crit"`
	Timestamp  int64  `json:"timestamp"`
}

type CombatService struct {
	redisClient *redis.Client
}

func main() {
	// Configurar logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// Conectar ao Redis
	redisClient := redis.NewClient(&redis.Options{
		Addr: os.Getenv("REDIS_URL"),
		DB:   0,
	})

	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		slog.Error("Failed to connect to Redis", "error", err)
		os.Exit(1)
	}

	service := &CombatService{
		redisClient: redisClient,
	}

	// Subscrever para eventos de combate
	pubsub := redisClient.Subscribe(ctx, "player:attacks", "combat:calculate")
	defer pubsub.Close()

	// Processar mensagens
	go service.processCombatEvents(ctx, pubsub)

	// Iniciar validador anti-cheat
	go service.antiCheatValidator(ctx)

	slog.Info("Combat service started")

	// Aguardar sinal de término
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("Shutting down combat service...")
}

func (s *CombatService) processCombatEvents(ctx context.Context, pubsub *redis.PubSub) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			msg, err := pubsub.ReceiveMessage(ctx)
			if err != nil {
				slog.Error("Failed to receive message", "error", err)
				continue
			}

			switch msg.Channel {
			case "player:attacks":
				var attackData map[string]interface{}
				if err := json.Unmarshal([]byte(msg.Payload), &attackData); err != nil {
					slog.Error("Failed to unmarshal attack", "error", err)
					continue
				}
				s.handleAttack(attackData)

			case "combat:calculate":
				var combatData map[string]interface{}
				if err := json.Unmarshal([]byte(msg.Payload), &combatData); err != nil {
					slog.Error("Failed to unmarshal combat", "error", err)
					continue
				}
				s.calculateDamage(combatData)
			}
		}
	}
}

func (s *CombatService) handleAttack(attackData map[string]interface{}) {
	attackerID, ok := attackData["attacker"].(string)
	if !ok {
		return
	}

	targetID, ok := attackData["target"].(string)
	if !ok {
		return
	}

	// Buscar stats do atacante e alvo
	attackerStats := s.getPlayerStats(attackerID)
	targetStats := s.getPlayerStats(targetID)

	// Calcular dano
	damage := s.calculateDamageValue(attackerStats, targetStats)
	isCrit := s.isCriticalHit(attackerStats)

	// Validar se o dano é plausível (anti-cheat)
	if !s.validateDamage(damage, attackerStats, targetStats) {
		slog.Warn("Potential cheating detected", "attacker", attackerID, "damage", damage)
		s.reportCheater(attackerID)
		return
	}

	// Criar evento de combate
	event := CombatEvent{
		AttackerID: attackerID,
		TargetID:   targetID,
		Damage:     damage,
		IsCrit:     isCrit,
		Timestamp:  time.Now().Unix(),
	}

	// Publicar resultado
	eventJSON, _ := json.Marshal(event)
	s.redisClient.Publish(context.Background(), "combat:result", eventJSON)

	// Atualizar HP do alvo
	s.updatePlayerHP(targetID, -damage)

	slog.Info("Combat event processed", "attacker", attackerID, "target", targetID, "damage", damage)
}

func (s *CombatService) calculateDamage(combatData map[string]interface{}) {
	// Implementar diferentes tipos de cálculo de dano
	attackType, _ := combatData["type"].(string)

	switch attackType {
	case "melee":
		s.calculateMeleeDamage(combatData)
	case "magic":
		s.calculateMagicDamage(combatData)
	case "ranged":
		s.calculateRangedDamage(combatData)
	default:
		s.calculateMeleeDamage(combatData)
	}
}

func (s *CombatService) calculateDamageValue(attacker, target CombatStats) int {
	// Fórmula base de dano
	baseDamage := attacker.Attack - target.Defense
	if baseDamage < 1 {
		baseDamage = 1
	}

	// Variação aleatória (±20%)
	variation := 0.8 + rand.Float64()*0.4
	damage := int(float64(baseDamage) * variation)

	return damage
}

func (s *CombatService) isCriticalHit(stats CombatStats) bool {
	critChance := float64(stats.Crit) / 100.0
	return rand.Float64() < critChance
}

func (s *CombatService) calculateMeleeDamage(data map[string]interface{}) {
	// Lógica específica para dano corpo a corpo
	strength, _ := data["strength"].(float64)
	defense, _ := data["defense"].(float64)

	damage := int(strength*2 - defense)
	if damage < 0 {
		damage = 0
	}

	data["damage"] = damage
	s.publishDamageResult(data)
}

func (s *CombatService) calculateMagicDamage(data map[string]interface{}) {
	// Lógica específica para dano mágico
	intelligence, _ := data["intelligence"].(float64)
	magicResist, _ := data["magic_resist"].(float64)

	damage := int(intelligence*1.5 - magicResist)
	if damage < 0 {
		damage = 0
	}

	data["damage"] = damage
	s.publishDamageResult(data)
}

func (s *CombatService) calculateRangedDamage(data map[string]interface{}) {
	// Lógica específica para dano à distância
	dexterity, _ := data["dexterity"].(float64)
	distance, _ := data["distance"].(float64)

	damage := int(dexterity * (1 - distance/100))
	if damage < 0 {
		damage = 0
	}

	data["damage"] = damage
	s.publishDamageResult(data)
}

func (s *CombatService) publishDamageResult(data map[string]interface{}) {
	resultJSON, _ := json.Marshal(data)
	s.redisClient.Publish(context.Background(), "combat:damage_calculated", resultJSON)
}

func (s *CombatService) getPlayerStats(playerID string) CombatStats {
	ctx := context.Background()

	// Tentar buscar do cache
	cached, err := s.redisClient.Get(ctx, "player:stats:"+playerID).Result()
	if err == nil {
		var stats CombatStats
		json.Unmarshal([]byte(cached), &stats)
		return stats
	}

	// Stats padrão (em produção, buscar do banco)
	stats := CombatStats{
		Attack:  50,
		Defense: 30,
		Speed:   40,
		Crit:    10,
	}

	// Cache por 5 minutos
	statsJSON, _ := json.Marshal(stats)
	s.redisClient.Set(ctx, "player:stats:"+playerID, statsJSON, 5*time.Minute)

	return stats
}

func (s *CombatService) updatePlayerHP(playerID string, delta int) {
	ctx := context.Background()

	// Atualizar HP no Redis
	key := "player:hp:" + playerID
	newHP, err := s.redisClient.IncrBy(ctx, key, int64(delta)).Result()
	if err != nil {
		slog.Error("Failed to update HP", "error", err)
		return
	}

	// Verificar se morreu
	if newHP <= 0 {
		s.handlePlayerDeath(playerID)
	}

	// Publicar atualização
	hpUpdate := map[string]interface{}{
		"player_id": playerID,
		"hp":        newHP,
		"delta":     delta,
	}

	updateJSON, _ := json.Marshal(hpUpdate)
	s.redisClient.Publish(ctx, "player:hp_update", updateJSON)
}

func (s *CombatService) handlePlayerDeath(playerID string) {
	slog.Info("Player died", "player_id", playerID)

	deathEvent := map[string]interface{}{
		"player_id": playerID,
		"timestamp": time.Now().Unix(),
	}

	eventJSON, _ := json.Marshal(deathEvent)
	s.redisClient.Publish(context.Background(), "player:death", eventJSON)

	// Resetar HP
	s.redisClient.Set(context.Background(), "player:hp:"+playerID, 100, 0)
}

func (s *CombatService) validateDamage(damage int, attacker, target CombatStats) bool {
	maxPossibleDamage := attacker.Attack * 2
	minPossibleDamage := 1

	if damage > maxPossibleDamage || damage < minPossibleDamage {
		return false
	}

	// Verificar se o dano é muito alto para o nível
	if damage > 1000 {
		return false
	}

	return true
}

func (s *CombatService) reportCheater(playerID string) {
	cheatReport := map[string]interface{}{
		"player_id": playerID,
		"reason":    "suspicious_damage",
		"timestamp": time.Now().Unix(),
	}

	reportJSON, _ := json.Marshal(cheatReport)
	s.redisClient.Publish(context.Background(), "anti-cheat:report", reportJSON)
}

func (s *CombatService) antiCheatValidator(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.validateAllPlayers()
		}
	}
}

func (s *CombatService) validateAllPlayers() {
	// Implementar validação periódica de todos os jogadores
	// Verificar estatísticas suspeitas, velocidade de ataque, etc.
	slog.Info("Running anti-cheat validation")
}

// Função auxiliar para fórmulas matemáticas
func calculateDistance(x1, y1, x2, y2 float64) float64 {
	return math.Sqrt(math.Pow(x2-x1, 2) + math.Pow(y2-y1, 2))
}