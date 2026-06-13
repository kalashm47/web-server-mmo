// cmd/player-service/main.go
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type Player struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	Level     int    `json:"level"`
	Exp       int    `json:"exp"`
	HP        int    `json:"hp"`
	MaxHP     int    `json:"max_hp"`
	Mana      int    `json:"mana"`
	MaxMana   int    `json:"max_mana"`
	CreatedAt string `json:"created_at"`
}

type PlayerService struct {
	db          *pgxpool.Pool
	redisClient *redis.Client
}

func main() {
	// Configurar logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// Conectar ao PostgreSQL
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://mmo_user:mmo_password@localhost:5432/mmo_game"
	}

	db, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		slog.Error("Failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	// Conectar ao Redis
	redisClient := redis.NewClient(&redis.Options{
		Addr: os.Getenv("REDIS_URL"),
		DB:   0,
	})

	// Testar conexões
	ctx := context.Background()
	if err := db.Ping(ctx); err != nil {
		slog.Error("Database ping failed", "error", err)
		os.Exit(1)
	}

	if err := redisClient.Ping(ctx).Err(); err != nil {
		slog.Error("Redis ping failed", "error", err)
		os.Exit(1)
	}

	service := &PlayerService{
		db:          db,
		redisClient: redisClient,
	}

	// Subscrever para eventos do Redis
	pubsub := redisClient.Subscribe(ctx, "player:create", "player:get", "player:update")
	defer pubsub.Close()

	slog.Info("Player service started")

	// Processar mensagens
	go service.processMessages(ctx, pubsub)

	// Aguardar sinal de término
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("Shutting down player service...")
}

func (s *PlayerService) processMessages(ctx context.Context, pubsub *redis.PubSub) {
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
			case "player:create":
				var player Player
				if err := json.Unmarshal([]byte(msg.Payload), &player); err != nil {
					slog.Error("Failed to unmarshal player", "error", err)
					continue
				}
				s.createPlayer(ctx, &player)

			case "player:get":
				var req map[string]string
				if err := json.Unmarshal([]byte(msg.Payload), &req); err != nil {
					slog.Error("Failed to unmarshal request", "error", err)
					continue
				}
				s.getPlayer(ctx, req["id"])

			case "player:update":
				var player Player
				if err := json.Unmarshal([]byte(msg.Payload), &player); err != nil {
					slog.Error("Failed to unmarshal player", "error", err)
					continue
				}
				s.updatePlayer(ctx, &player)
			}
		}
	}
}

func (s *PlayerService) createPlayer(ctx context.Context, player *Player) error {
	query := `INSERT INTO players (id, username, email, level, exp, hp, max_hp, mana, max_mana) 
	          VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	_, err := s.db.Exec(ctx, query,
		player.ID, player.Username, player.Email,
		player.Level, player.Exp, player.HP, player.MaxHP,
		player.Mana, player.MaxMana)

	if err != nil {
		slog.Error("Failed to create player", "error", err)
		return err
	}

	// Cache no Redis
	playerJSON, _ := json.Marshal(player)
	s.redisClient.Set(ctx, "player:"+player.ID, playerJSON, 1*time.Hour)

	slog.Info("Player created", "id", player.ID, "username", player.Username)
	return nil
}

func (s *PlayerService) getPlayer(ctx context.Context, id string) (*Player, error) {
	// Tentar cache primeiro
	cached, err := s.redisClient.Get(ctx, "player:"+id).Result()
	if err == nil {
		var player Player
		json.Unmarshal([]byte(cached), &player)
		return &player, nil
	}

	// Buscar do banco
	query := `SELECT id, username, email, level, exp, hp, max_hp, mana, max_mana, created_at 
	          FROM players WHERE id = $1`

	var player Player
	err = s.db.QueryRow(ctx, query, id).Scan(
		&player.ID, &player.Username, &player.Email,
		&player.Level, &player.Exp, &player.HP, &player.MaxHP,
		&player.Mana, &player.MaxMana, &player.CreatedAt)

	if err != nil {
		slog.Error("Failed to get player", "error", err)
		return nil, err
	}

	// Armazenar no cache
	playerJSON, _ := json.Marshal(player)
	s.redisClient.Set(ctx, "player:"+id, playerJSON, 1*time.Hour)

	return &player, nil
}

func (s *PlayerService) updatePlayer(ctx context.Context, player *Player) error {
	query := `UPDATE players SET level=$1, exp=$2, hp=$3, mana=$4 WHERE id=$5`

	_, err := s.db.Exec(ctx, query, player.Level, player.Exp, player.HP, player.Mana, player.ID)
	if err != nil {
		slog.Error("Failed to update player", "error", err)
		return err
	}

	// Atualizar cache
	playerJSON, _ := json.Marshal(player)
	s.redisClient.Set(ctx, "player:"+player.ID, playerJSON, 1*time.Hour)

	slog.Info("Player updated", "id", player.ID)
	return nil
}