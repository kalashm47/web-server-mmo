// cmd/world-service/main.go
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
)

type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type PlayerState struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Position Position `json:"position"`
	HP       int      `json:"hp"`
	Level    int      `json:"level"`
}

type WorldService struct {
	redisClient *redis.Client
	players     map[string]*PlayerState
	mu          sync.RWMutex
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

	service := &WorldService{
		redisClient: redisClient,
		players:     make(map[string]*PlayerState),
	}

	// Subscrever para eventos
	pubsub := redisClient.Subscribe(ctx, "player:moves", "player:join", "player:leave")
	defer pubsub.Close()

	// Iniciar game loop
	go service.gameLoop(ctx)

	// Processar mensagens
	go service.processMessages(ctx, pubsub)

	slog.Info("World service started")

	// Aguardar sinal de término
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("Shutting down world service...")
}

func (s *WorldService) processMessages(ctx context.Context, pubsub *redis.PubSub) {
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
			case "player:moves":
				var moveData map[string]interface{}
				if err := json.Unmarshal([]byte(msg.Payload), &moveData); err != nil {
					slog.Error("Failed to unmarshal move", "error", err)
					continue
				}
				s.updatePlayerPosition(moveData)

			case "player:join":
				var player PlayerState
				if err := json.Unmarshal([]byte(msg.Payload), &player); err != nil {
					slog.Error("Failed to unmarshal player", "error", err)
					continue
				}
				s.addPlayer(&player)

			case "player:leave":
				var data map[string]string
				if err := json.Unmarshal([]byte(msg.Payload), &data); err != nil {
					slog.Error("Failed to unmarshal leave", "error", err)
					continue
				}
				s.removePlayer(data["id"])
			}
		}
	}
}

func (s *WorldService) updatePlayerPosition(data map[string]interface{}) {
	s.mu.Lock()
	defer s.mu.Unlock()

	userID, ok := data["userID"].(string)
	if !ok {
		return
	}

	player, exists := s.players[userID]
	if !exists {
		return
	}

	if x, ok := data["x"].(float64); ok {
		player.Position.X = x
	}
	if y, ok := data["y"].(float64); ok {
		player.Position.Y = y
	}

	// Broadcast para outros jogadores
	s.broadcastPlayerUpdate(player)
}

func (s *WorldService) addPlayer(player *PlayerState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.players[player.ID] = player
	slog.Info("Player joined world", "id", player.ID, "name", player.Name)

	// Notificar outros jogadores
	s.broadcastPlayerJoin(player)
}

func (s *WorldService) removePlayer(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.players, id)
	slog.Info("Player left world", "id", id)

	// Notificar outros jogadores
	s.broadcastPlayerLeave(id)
}

func (s *WorldService) gameLoop(ctx context.Context) {
	ticker := time.NewTicker(100 * time.Millisecond) // 10 ticks por segundo
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.updateWorld()
		}
	}
}

func (s *WorldService) updateWorld() {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Processar lógica do mundo aqui
	// Ex: Spawnar monstros, processar eventos, etc.

	// Publicar estado do mundo
	worldState := map[string]interface{}{
		"timestamp": time.Now().Unix(),
		"players":   s.players,
		"zones":     s.getZones(),
	}

	stateJSON, _ := json.Marshal(worldState)
	s.redisClient.Publish(context.Background(), "world:state", stateJSON)
}

func (s *WorldService) broadcastPlayerUpdate(player *PlayerState) {
	updateJSON, _ := json.Marshal(map[string]interface{}{
		"type":   "player_update",
		"player": player,
	})

	s.redisClient.Publish(context.Background(), "world:updates", updateJSON)
}

func (s *WorldService) broadcastPlayerJoin(player *PlayerState) {
	joinJSON, _ := json.Marshal(map[string]interface{}{
		"type":   "player_join",
		"player": player,
	})

	s.redisClient.Publish(context.Background(), "world:updates", joinJSON)
}

func (s *WorldService) broadcastPlayerLeave(id string) {
	leaveJSON, _ := json.Marshal(map[string]interface{}{
		"type": "player_leave",
		"id":   id,
	})

	s.redisClient.Publish(context.Background(), "world:updates", leaveJSON)
}

func (s *WorldService) getZones() map[string][]string {
	// Implementar lógica de zonas
	return map[string][]string{
		"forest": {"zone_1", "zone_2"},
		"desert": {"zone_3", "zone_4"},
	}
}