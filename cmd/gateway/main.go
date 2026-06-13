// cmd/gateway/main.go
package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

type GatewayServer struct {
	upgrader    websocket.Upgrader
	redisClient *redis.Client
	clients     map[*websocket.Conn]string
}

func main() {
	// Configurar logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// Conectar ao Redis
	redisClient := redis.NewClient(&redis.Options{
		Addr:     os.Getenv("REDIS_URL"),
		Password: "",
		DB:       0,
	})

	// Testar conexão Redis
	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		slog.Error("Failed to connect to Redis", "error", err)
		os.Exit(1)
	}

	server := &GatewayServer{
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool {
				return true // Em produção, verificar origem
			},
		},
		redisClient: redisClient,
		clients:     make(map[*websocket.Conn]string),
	}

	// Configurar rotas HTTP
	http.HandleFunc("/ws", server.handleWebSocket)
	http.HandleFunc("/health", server.handleHealth)

	// Servidor HTTP
	srv := &http.Server{
		Addr:         ":8080",
		Handler:      nil,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Iniciar servidor em goroutine
	go func() {
		slog.Info("Gateway server starting on :8080")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("Failed to start server", "error", err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("Shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("Server forced to shutdown", "error", err)
	}

	slog.Info("Server exited")
}

func (s *GatewayServer) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Autenticar token
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Error(w, "Token required", http.StatusUnauthorized)
		return
	}

	// Validar token no Redis/Supabase
	userID, err := s.authenticate(token)
	if err != nil {
		http.Error(w, "Invalid token", http.StatusUnauthorized)
		return
	}

	// Upgrade para WebSocket
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Error("Failed to upgrade connection", "error", err)
		return
	}
	defer conn.Close()

	// Registrar cliente
	s.clients[conn] = userID
	defer delete(s.clients, conn)

	// Registrar presença no Redis
	ctx := context.Background()
	s.redisClient.Set(ctx, "user:"+userID+":online", "true", 5*time.Minute)
	defer s.redisClient.Del(ctx, "user:"+userID+":online")

	slog.Info("Client connected", "userID", userID)

	// Loop de mensagens
	for {
		var msg map[string]interface{}
		err := conn.ReadJSON(&msg)
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Error("WebSocket error", "error", err)
			}
			break
		}

		// Processar mensagem
		s.handleMessage(userID, msg, conn)
	}
}

func (s *GatewayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func (s *GatewayServer) authenticate(token string) (string, error) {
	// Implementar validação com Supabase
	// Por enquanto, retorna ID mockado
	ctx := context.Background()
	userID, err := s.redisClient.Get(ctx, "token:"+token).Result()
	if err != nil {
		return "", err
	}
	return userID, nil
}

func (s *GatewayServer) handleMessage(userID string, msg map[string]interface{}, conn *websocket.Conn) {
	msgType, ok := msg["type"].(string)
	if !ok {
		return
	}

	switch msgType {
	case "move":
		s.handleMove(userID, msg)
	case "attack":
		s.handleAttack(userID, msg)
	case "chat":
		s.handleChat(userID, msg)
	default:
		slog.Warn("Unknown message type", "type", msgType)
	}
}

func (s *GatewayServer) handleMove(userID string, msg map[string]interface{}) {
	// Publicar movimento no Redis para outros serviços
	ctx := context.Background()
	s.redisClient.Publish(ctx, "player:moves", map[string]interface{}{
		"userID": userID,
		"x":      msg["x"],
		"y":      msg["y"],
	})
}

func (s *GatewayServer) handleAttack(userID string, msg map[string]interface{}) {
	ctx := context.Background()
	s.redisClient.Publish(ctx, "player:attacks", map[string]interface{}{
		"attacker": userID,
		"target":   msg["target"],
		"damage":   msg["damage"],
	})
}

func (s *GatewayServer) handleChat(userID string, msg map[string]interface{}) {
	ctx := context.Background()
	s.redisClient.Publish(ctx, "chat:messages", map[string]interface{}{
		"userID":  userID,
		"channel": msg["channel"],
		"message": msg["message"],
	})
}