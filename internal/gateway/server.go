// internal/gateway/server.go
package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
)

// GatewayServer represents the main gateway server that handles WebSocket and HTTP connections
type GatewayServer struct {
	// Configuration
	config *ServerConfig
	
	// HTTP server
	httpServer *http.Server
	
	// WebSocket upgrader
	upgrader websocket.Upgrader
	
	// Redis client for session management
	redisClient *redis.Client
	
	// Client connections management
	clients      map[*websocket.Conn]*ClientInfo
	clientsMutex sync.RWMutex
	
	// Hub for message broadcasting
	hub *Hub
	
	// Service clients for internal communication
	serviceClients map[string]*ServiceClient
	
	// Shutdown handling
	shutdownChan chan struct{}
	wg           sync.WaitGroup
	
	// Metrics
	metrics *ServerMetrics
}

// ServerConfig holds configuration for the gateway server
type ServerConfig struct {
	// HTTP configuration
	Host              string
	Port              int
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	MaxHeaderBytes    int
	
	// WebSocket configuration
	WSReadBufferSize  int
	WSWriteBufferSize int
	WSMaxMessageSize  int64
	
	// TLS configuration
	EnableTLS         bool
	TLSCertFile       string
	TLSKeyFile        string
	
	// Session configuration
	SessionTTL        time.Duration
	HeartbeatInterval time.Duration
	
	// Rate limiting
	RateLimitRequests int
	RateLimitDuration time.Duration
	
	// CORS
	AllowedOrigins    []string
	
	// Security
	EnableCSP         bool
	EnableHSTS        bool
	
	// Services
	ServiceEndpoints  map[string]string
}

// ClientInfo stores information about connected WebSocket clients
type ClientInfo struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Username     string    `json:"username"`
	SessionID    string    `json:"session_id"`
	ConnectedAt  time.Time `json:"connected_at"`
	LastActive   time.Time `json:"last_active"`
	IPAddress    string    `json:"ip_address"`
	UserAgent    string    `json:"user_agent"`
	CharacterID  string    `json:"character_id"`
	Room         string    `json:"room"`
	IsAuthenticated bool   `json:"is_authenticated"`
}

// ServerMetrics tracks server performance metrics
type ServerMetrics struct {
	TotalConnections   int64
	ActiveConnections  int64
	TotalMessages      int64
	MessagesPerSecond  int64
	Errors             int64
	mu                 sync.RWMutex
}

// Message represents a message sent between client and server
type Message struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Data      map[string]interface{} `json:"data"`
	Timestamp int64                  `json:"timestamp"`
	From      string                 `json:"from"`
	To        string                 `json:"to,omitempty"`
}

// NewGatewayServer creates a new gateway server instance
func NewGatewayServer(config *ServerConfig, redisClient *redis.Client) *GatewayServer {
	// Set default values if not provided
	if config == nil {
		config = DefaultServerConfig()
	}
	
	// Configure WebSocket upgrader
	upgrader := websocket.Upgrader{
		ReadBufferSize:  config.WSReadBufferSize,
		WriteBufferSize: config.WSWriteBufferSize,
		CheckOrigin: func(r *http.Request) bool {
			return checkOrigin(r, config.AllowedOrigins)
		},
	}
	
	server := &GatewayServer{
		config:         config,
		redisClient:    redisClient,
		upgrader:       upgrader,
		clients:        make(map[*websocket.Conn]*ClientInfo),
		hub:            NewHub(),
		serviceClients: make(map[string]*ServiceClient),
		shutdownChan:   make(chan struct{}),
		metrics:        &ServerMetrics{},
	}
	
	// Setup HTTP server
	server.httpServer = &http.Server{
		Addr:           fmt.Sprintf("%s:%d", config.Host, config.Port),
		Handler:        server.setupRoutes(),
		ReadTimeout:    config.ReadTimeout,
		WriteTimeout:   config.WriteTimeout,
		IdleTimeout:    config.IdleTimeout,
		MaxHeaderBytes: config.MaxHeaderBytes,
	}
	
	return server
}

// DefaultServerConfig returns a default server configuration
func DefaultServerConfig() *ServerConfig {
	return &ServerConfig{
		Host:              "0.0.0.0",
		Port:              8080,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MB
		WSReadBufferSize:  1024,
		WSWriteBufferSize: 1024,
		WSMaxMessageSize:  512 * 1024, // 512 KB
		EnableTLS:         false,
		SessionTTL:        30 * time.Minute,
		HeartbeatInterval: 30 * time.Second,
		RateLimitRequests: 100,
		RateLimitDuration: time.Minute,
		AllowedOrigins:    []string{"*"},
		EnableCSP:         true,
		EnableHSTS:        true,
		ServiceEndpoints:  make(map[string]string),
	}
}

// Start starts the gateway server
func (s *GatewayServer) Start() error {
	// Start hub for message broadcasting
	go s.hub.Run()
	
	// Start heartbeat checker
	go s.heartbeatChecker()
	
	// Start metrics reporter
	go s.metricsReporter()
	
	// Connect to internal services
	if err := s.connectToServices(); err != nil {
		return fmt.Errorf("failed to connect to services: %w", err)
	}
	
	// Start HTTP server
	go func() {
		var err error
		if s.config.EnableTLS {
			slog.Info("Starting HTTPS gateway server", 
				"address", s.httpServer.Addr,
				"tls", true)
			err = s.httpServer.ListenAndServeTLS(s.config.TLSCertFile, s.config.TLSKeyFile)
		} else {
			slog.Info("Starting HTTP gateway server", 
				"address", s.httpServer.Addr,
				"tls", false)
			err = s.httpServer.ListenAndServe()
		}
		
		if err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server error", "error", err)
		}
	}()
	
	// Wait for shutdown signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	
	slog.Info("Shutting down gateway server...")
	
	return s.Shutdown()
}

// Shutdown gracefully shuts down the server
func (s *GatewayServer) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	
	// Close all client connections
	s.closeAllClients()
	
	// Shutdown HTTP server
	if err := s.httpServer.Shutdown(ctx); err != nil {
		slog.Error("HTTP server shutdown error", "error", err)
		return err
	}
	
	// Wait for all goroutines to finish
	s.wg.Wait()
	
	slog.Info("Gateway server shutdown complete")
	return nil
}

// setupRoutes configures all HTTP routes
func (s *GatewayServer) setupRoutes() http.Handler {
	mux := http.NewServeMux()
	
	// WebSocket endpoint
	mux.HandleFunc("/ws", s.handleWebSocket)
	
	// Health check endpoints
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/ready", s.handleReadiness)
	mux.HandleFunc("/metrics", s.handleMetrics)
	
	// API routes
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/players", s.handleGetPlayers)
	mux.HandleFunc("/api/player/", s.handlePlayerInfo)
	
	// Admin routes (protected)
	mux.HandleFunc("/admin/stats", s.handleAdminStats)
	mux.HandleFunc("/admin/broadcast", s.handleAdminBroadcast)
	
	// Apply global middleware
	handler := s.applyGlobalMiddleware(mux)
	
	return handler
}

// handleWebSocket handles WebSocket connection upgrades
func (s *GatewayServer) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	// Extract authentication token
	token := r.URL.Query().Get("token")
	if token == "" {
		s.sendError(w, "Missing authentication token", http.StatusUnauthorized)
		return
	}
	
	// Validate token
	userInfo, err := s.authenticateToken(r.Context(), token)
	if err != nil {
		s.sendError(w, "Invalid authentication token", http.StatusUnauthorized)
		return
	}
	
	// Check if user is banned
	if s.isUserBanned(r.Context(), userInfo.UserID) {
		s.sendError(w, "User is banned", http.StatusForbidden)
		return
	}
	
	// Upgrade connection to WebSocket
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Error("WebSocket upgrade failed", "error", err)
		s.sendError(w, "Failed to upgrade connection", http.StatusInternalServerError)
		return
	}
	
	// Create client info
	clientInfo := &ClientInfo{
		ID:              generateClientID(),
		UserID:          userInfo.UserID,
		Username:        userInfo.Username,
		SessionID:       userInfo.SessionID,
		ConnectedAt:     time.Now(),
		LastActive:      time.Now(),
		IPAddress:       s.getClientIP(r),
		UserAgent:       r.UserAgent(),
		IsAuthenticated: true,
	}
	
	// Register client
	s.registerClient(conn, clientInfo)
	
	// Register client with hub
	s.hub.Register <- conn
	
	// Start message handler for this connection
	go s.handleClientMessages(conn, clientInfo)
	
	// Update metrics
	s.metrics.mu.Lock()
	s.metrics.TotalConnections++
	s.metrics.ActiveConnections++
	s.metrics.mu.Unlock()
	
	slog.Info("Client connected", 
		"client_id", clientInfo.ID,
		"user_id", clientInfo.UserID,
		"username", clientInfo.Username,
		"ip", clientInfo.IPAddress)
	
	// Send welcome message
	s.sendWelcomeMessage(conn, clientInfo)
	
	// Broadcast player join event
	s.broadcastPlayerJoin(clientInfo)
}

// handleClientMessages processes messages from a WebSocket client
func (s *GatewayServer) handleClientMessages(conn *websocket.Conn, clientInfo *ClientInfo) {
	defer func() {
		s.unregisterClient(conn)
		conn.Close()
	}()
	
	// Set read deadline
	conn.SetReadDeadline(time.Now().Add(s.config.HeartbeatInterval))
	
	// Set ping/pong handlers
	conn.SetPingHandler(func(appData string) error {
		conn.SetReadDeadline(time.Now().Add(s.config.HeartbeatInterval))
		clientInfo.LastActive = time.Now()
		return conn.WriteMessage(websocket.PongMessage, []byte{})
	})
	
	conn.SetPongHandler(func(appData string) error {
		conn.SetReadDeadline(time.Now().Add(s.config.HeartbeatInterval))
		clientInfo.LastActive = time.Now()
		return nil
	})
	
	// Set message size limit
	conn.SetReadLimit(s.config.WSMaxMessageSize)
	
	for {
		var message Message
		err := conn.ReadJSON(&message)
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Error("WebSocket read error", "error", err, "client_id", clientInfo.ID)
			}
			break
		}
		
		// Update last active timestamp
		clientInfo.LastActive = time.Now()
		
		// Update metrics
		s.metrics.mu.Lock()
		s.metrics.TotalMessages++
		s.metrics.mu.Unlock()
		
		// Process message based on type
		s.processMessage(conn, clientInfo, &message)
	}
}

// processMessage routes messages to the appropriate handler
func (s *GatewayServer) processMessage(conn *websocket.Conn, clientInfo *ClientInfo, message *Message) {
	message.Timestamp = time.Now().Unix()
	message.From = clientInfo.UserID
	
	switch message.Type {
	case "ping":
		s.handlePing(conn, message)
	case "move":
		s.handleMoveMessage(clientInfo, message)
	case "attack":
		s.handleAttackMessage(clientInfo, message)
	case "chat":
		s.handleChatMessage(clientInfo, message)
	case "emote":
		s.handleEmoteMessage(clientInfo, message)
	case "command":
		s.handleCommandMessage(clientInfo, message)
	case "join_room":
		s.handleJoinRoom(clientInfo, message)
	case "leave_room":
		s.handleLeaveRoom(clientInfo, message)
	case "sync_request":
		s.handleSyncRequest(clientInfo, message)
	default:
		slog.Warn("Unknown message type", "type", message.Type, "client_id", clientInfo.ID)
		s.sendErrorMessage(conn, "Unknown message type")
	}
}

// ========== MESSAGE HANDLERS ==========

func (s *GatewayServer) handlePing(conn *websocket.Conn, message *Message) {
	response := Message{
		ID:   generateMessageID(),
		Type: "pong",
		Data: map[string]interface{}{
			"timestamp": time.Now().Unix(),
		},
		Timestamp: time.Now().Unix(),
	}
	
	conn.WriteJSON(response)
}

func (s *GatewayServer) handleMoveMessage(clientInfo *ClientInfo, message *Message) {
	// Validate position data
	x, okX := message.Data["x"].(float64)
	y, okY := message.Data["y"].(float64)
	
	if !okX || !okY {
		return
	}
	
	// Store position in Redis
	ctx := context.Background()
	positionKey := fmt.Sprintf("player:pos:%s", clientInfo.UserID)
	s.redisClient.Set(ctx, positionKey, fmt.Sprintf("%f,%f", x, y), 5*time.Minute)
	
	// Broadcast movement to nearby players
	broadcastMsg := Message{
		Type: "player_moved",
		Data: map[string]interface{}{
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
			"x":         x,
			"y":         y,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.hub.BroadcastToRoom(clientInfo.Room, &broadcastMsg)
}

func (s *GatewayServer) handleAttackMessage(clientInfo *ClientInfo, message *Message) {
	targetID, ok := message.Data["target_id"].(string)
	if !ok {
		return
	}
	
	// Forward to combat service via Redis
	ctx := context.Background()
	attackEvent := map[string]interface{}{
		"attacker_id": clientInfo.UserID,
		"target_id":   targetID,
		"damage":      message.Data["damage"],
		"skill_id":    message.Data["skill_id"],
	}
	
	eventJSON, _ := json.Marshal(attackEvent)
	s.redisClient.Publish(ctx, "combat:attack", eventJSON)
}

func (s *GatewayServer) handleChatMessage(clientInfo *ClientInfo, message *Message) {
	chatMsg, ok := message.Data["message"].(string)
	if !ok || chatMsg == "" {
		return
	}
	
	// Check if player is muted
	if s.isPlayerMuted(context.Background(), clientInfo.UserID) {
		s.sendErrorMessageByID(clientInfo.UserID, "You are muted")
		return
	}
	
	// Determine chat channel
	channel, _ := message.Data["channel"].(string)
	if channel == "" {
		channel = "global"
	}
	
	// Create chat message
	chatMessage := Message{
		Type: "chat",
		Data: map[string]interface{}{
			"channel":   channel,
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
			"message":   s.filterProfanity(chatMsg),
			"timestamp": time.Now().Unix(),
		},
		Timestamp: time.Now().Unix(),
	}
	
	// Broadcast to appropriate channel
	switch channel {
	case "global":
		s.hub.BroadcastToAll(&chatMessage)
	case "guild":
		// Get guild members and broadcast
		s.broadcastToGuild(clientInfo.UserID, &chatMessage)
	case "party":
		// Get party members and broadcast
		s.broadcastToParty(clientInfo.UserID, &chatMessage)
	default:
		s.hub.BroadcastToRoom(channel, &chatMessage)
	}
	
	// Store chat history in Redis
	s.storeChatMessage(context.Background(), channel, &chatMessage)
}

func (s *GatewayServer) handleEmoteMessage(clientInfo *ClientInfo, message *Message) {
	emoteID, _ := message.Data["emote_id"].(string)
	
	emoteMsg := Message{
		Type: "emote",
		Data: map[string]interface{}{
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
			"emote_id":  emoteID,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.hub.BroadcastToRoom(clientInfo.Room, &emoteMsg)
}

func (s *GatewayServer) handleCommandMessage(clientInfo *ClientInfo, message *Message) {
	command, _ := message.Data["command"].(string)
	
	switch command {
	case "/who":
		s.sendWhoList(clientInfo.UserID)
	case "/ping":
		s.sendPongResponse(clientInfo.UserID)
	default:
		s.sendErrorMessageByID(clientInfo.UserID, "Unknown command")
	}
}

func (s *GatewayServer) handleJoinRoom(clientInfo *ClientInfo, message *Message) {
	roomName, ok := message.Data["room"].(string)
	if !ok {
		return
	}
	
	// Leave current room
	if clientInfo.Room != "" {
		s.hub.LeaveRoom(clientInfo.Room, clientInfo.UserID)
	}
	
	// Join new room
	clientInfo.Room = roomName
	s.hub.JoinRoom(roomName, clientInfo.UserID)
	
	// Send room state
	s.sendRoomState(clientInfo.UserID, roomName)
}

func (s *GatewayServer) handleLeaveRoom(clientInfo *ClientInfo, message *Message) {
	if clientInfo.Room != "" {
		s.hub.LeaveRoom(clientInfo.Room, clientInfo.UserID)
		clientInfo.Room = ""
	}
}

func (s *GatewayServer) handleSyncRequest(clientInfo *ClientInfo, message *Message) {
	// Send full game state to client
	s.sendGameState(clientInfo.UserID)
}

// ========== HELPER FUNCTIONS ==========

func (s *GatewayServer) registerClient(conn *websocket.Conn, clientInfo *ClientInfo) {
	s.clientsMutex.Lock()
	defer s.clientsMutex.Unlock()
	s.clients[conn] = clientInfo
	
	// Store in Redis
	ctx := context.Background()
	clientJSON, _ := json.Marshal(clientInfo)
	s.redisClient.Set(ctx, fmt.Sprintf("client:%s", clientInfo.ID), clientJSON, s.config.SessionTTL)
	s.redisClient.Set(ctx, fmt.Sprintf("user:online:%s", clientInfo.UserID), clientInfo.ID, s.config.SessionTTL)
}

func (s *GatewayServer) unregisterClient(conn *websocket.Conn) {
	s.clientsMutex.Lock()
	defer s.clientsMutex.Unlock()
	
	if clientInfo, exists := s.clients[conn]; exists {
		// Remove from Redis
		ctx := context.Background()
		s.redisClient.Del(ctx, fmt.Sprintf("client:%s", clientInfo.ID))
		s.redisClient.Del(ctx, fmt.Sprintf("user:online:%s", clientInfo.UserID))
		
		// Remove from hub
		s.hub.Unregister <- conn
		
		// Broadcast player leave
		s.broadcastPlayerLeave(clientInfo)
		
		// Remove from clients map
		delete(s.clients, conn)
		
		// Update metrics
		s.metrics.mu.Lock()
		s.metrics.ActiveConnections--
		s.metrics.mu.Unlock()
		
		slog.Info("Client disconnected", "client_id", clientInfo.ID, "user_id", clientInfo.UserID)
	}
}

func (s *GatewayServer) closeAllClients() {
	s.clientsMutex.Lock()
	defer s.clientsMutex.Unlock()
	
	for conn, clientInfo := range s.clients {
		s.sendErrorMessageByID(clientInfo.UserID, "Server is shutting down")
		conn.Close()
	}
	s.clients = make(map[*websocket.Conn]*ClientInfo)
}

func (s *GatewayServer) authenticateToken(ctx context.Context, token string) (*UserInfo, error) {
	// Check token in Redis
	tokenKey := fmt.Sprintf("token:%s", token)
	tokenData, err := s.redisClient.Get(ctx, tokenKey).Result()
	if err != nil {
		return nil, fmt.Errorf("invalid token")
	}
	
	var userInfo UserInfo
	if err := json.Unmarshal([]byte(tokenData), &userInfo); err != nil {
		return nil, err
	}
	
	return &userInfo, nil
}

func (s *GatewayServer) isUserBanned(ctx context.Context, userID string) bool {
	_, err := s.redisClient.Get(ctx, fmt.Sprintf("ban:%s", userID)).Result()
	return err == nil
}

func (s *GatewayServer) isPlayerMuted(ctx context.Context, userID string) bool {
	_, err := s.redisClient.Get(ctx, fmt.Sprintf("mute:%s", userID)).Result()
	return err == nil
}

func (s *GatewayServer) sendWelcomeMessage(conn *websocket.Conn, clientInfo *ClientInfo) {
	welcomeMsg := Message{
		ID:   generateMessageID(),
		Type: "welcome",
		Data: map[string]interface{}{
			"client_id":   clientInfo.ID,
			"user_id":     clientInfo.UserID,
			"username":    clientInfo.Username,
			"server_time": time.Now().Unix(),
			"message":     "Welcome to the game!",
		},
		Timestamp: time.Now().Unix(),
	}
	
	conn.WriteJSON(welcomeMsg)
}

func (s *GatewayServer) sendErrorMessage(conn *websocket.Conn, message string) {
	errorMsg := Message{
		ID:   generateMessageID(),
		Type: "error",
		Data: map[string]interface{}{
			"message": message,
		},
		Timestamp: time.Now().Unix(),
	}
	
	conn.WriteJSON(errorMsg)
}

func (s *GatewayServer) sendErrorMessageByID(userID string, message string) {
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	for conn, clientInfo := range s.clients {
		if clientInfo.UserID == userID {
			s.sendErrorMessage(conn, message)
			break
		}
	}
}

func (s *GatewayServer) broadcastPlayerJoin(clientInfo *ClientInfo) {
	joinMsg := Message{
		Type: "player_joined",
		Data: map[string]interface{}{
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.hub.BroadcastToAll(&joinMsg)
}

func (s *GatewayServer) broadcastPlayerLeave(clientInfo *ClientInfo) {
	leaveMsg := Message{
		Type: "player_left",
		Data: map[string]interface{}{
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.hub.BroadcastToAll(&leaveMsg)
}

func (s *GatewayServer) sendWhoList(userID string) {
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	players := make([]map[string]interface{}, 0)
	for _, clientInfo := range s.clients {
		players = append(players, map[string]interface{}{
			"username": clientInfo.Username,
			"location": clientInfo.Room,
		})
	}
	
	whoMsg := Message{
		Type: "who_response",
		Data: map[string]interface{}{
			"count":   len(players),
			"players": players,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.sendMessageToUser(userID, &whoMsg)
}

func (s *GatewayServer) sendPongResponse(userID string) {
	pongMsg := Message{
		Type: "pong_response",
		Data: map[string]interface{}{
			"message": "Pong!",
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.sendMessageToUser(userID, &pongMsg)
}

func (s *GatewayServer) sendRoomState(userID string, roomName string) {
	// Get players in room
	players := s.hub.GetRoomPlayers(roomName)
	
	stateMsg := Message{
		Type: "room_state",
		Data: map[string]interface{}{
			"room":    roomName,
			"players": players,
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.sendMessageToUser(userID, &stateMsg)
}

func (s *GatewayServer) sendGameState(userID string) {
	// Get all players and their positions
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	players := make([]map[string]interface{}, 0)
	for _, clientInfo := range s.clients {
		players = append(players, map[string]interface{}{
			"player_id": clientInfo.UserID,
			"username":  clientInfo.Username,
			"position":  s.getPlayerPosition(context.Background(), clientInfo.UserID),
		})
	}
	
	stateMsg := Message{
		Type: "game_state",
		Data: map[string]interface{}{
			"players": players,
			"timestamp": time.Now().Unix(),
		},
		Timestamp: time.Now().Unix(),
	}
	
	s.sendMessageToUser(userID, &stateMsg)
}

func (s *GatewayServer) sendMessageToUser(userID string, message *Message) {
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	for conn, clientInfo := range s.clients {
		if clientInfo.UserID == userID {
			conn.WriteJSON(message)
			break
		}
	}
}

func (s *GatewayServer) broadcastToGuild(userID string, message *Message) {
	// Get guild ID for user
	guildID, err := s.getPlayerGuild(context.Background(), userID)
	if err != nil {
		return
	}
	
	// Get guild members
	members, err := s.getGuildMembers(context.Background(), guildID)
	if err != nil {
		return
	}
	
	// Broadcast to all online guild members
	for _, memberID := range members {
		s.sendMessageToUser(memberID, message)
	}
}

func (s *GatewayServer) broadcastToParty(userID string, message *Message) {
	// Get party ID for user
	partyID, err := s.getPlayerParty(context.Background(), userID)
	if err != nil {
		return
	}
	
	// Get party members
	members, err := s.getPartyMembers(context.Background(), partyID)
	if err != nil {
		return
	}
	
	// Broadcast to all online party members
	for _, memberID := range members {
		s.sendMessageToUser(memberID, message)
	}
}

func (s *GatewayServer) getPlayerPosition(ctx context.Context, userID string) map[string]float64 {
	posKey := fmt.Sprintf("player:pos:%s", userID)
	posData, err := s.redisClient.Get(ctx, posKey).Result()
	if err != nil {
		return map[string]float64{"x": 0, "y": 0}
	}
	
	var x, y float64
	fmt.Sscanf(posData, "%f,%f", &x, &y)
	return map[string]float64{"x": x, "y": y}
}

func (s *GatewayServer) getPlayerGuild(ctx context.Context, userID string) (string, error) {
	return s.redisClient.Get(ctx, fmt.Sprintf("player:guild:%s", userID)).Result()
}

func (s *GatewayServer) getGuildMembers(ctx context.Context, guildID string) ([]string, error) {
	members, err := s.redisClient.SMembers(ctx, fmt.Sprintf("guild:%s:members", guildID)).Result()
	return members, err
}

func (s *GatewayServer) getPlayerParty(ctx context.Context, userID string) (string, error) {
	return s.redisClient.Get(ctx, fmt.Sprintf("player:party:%s", userID)).Result()
}

func (s *GatewayServer) getPartyMembers(ctx context.Context, partyID string) ([]string, error) {
	partyKey := fmt.Sprintf("party:%s", partyID)
	partyData, err := s.redisClient.Get(ctx, partyKey).Result()
	if err != nil {
		return nil, err
	}
	
	var party map[string]interface{}
	if err := json.Unmarshal([]byte(partyData), &party); err != nil {
		return nil, err
	}
	
	members, ok := party["members"].([]interface{})
	if !ok {
		return nil, fmt.Errorf("invalid party data")
	}
	
	result := make([]string, len(members))
	for i, m := range members {
		result[i] = m.(string)
	}
	
	return result, nil
}

func (s *GatewayServer) storeChatMessage(ctx context.Context, channel string, message *Message) {
	key := fmt.Sprintf("chat:%s:%s", channel, time.Now().Format("2006-01-02"))
	messageJSON, _ := json.Marshal(message)
	s.redisClient.LPush(ctx, key, messageJSON)
	s.redisClient.LTrim(ctx, key, 0, 99) // Keep last 100 messages
	s.redisClient.Expire(ctx, key, 24*time.Hour)
}

func (s *GatewayServer) filterProfanity(text string) string {
	// Implement profanity filtering
	// For now, just return the text
	return text
}

// ========== BACKGROUND TASKS ==========

func (s *GatewayServer) heartbeatChecker() {
	ticker := time.NewTicker(s.config.HeartbeatInterval)
	defer ticker.Stop()
	
	for {
		select {
		case <-s.shutdownChan:
			return
		case <-ticker.C:
			s.checkClientHeartbeats()
		}
	}
}

func (s *GatewayServer) checkClientHeartbeats() {
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	now := time.Now()
	for conn, clientInfo := range s.clients {
		if now.Sub(clientInfo.LastActive) > s.config.HeartbeatInterval*2 {
			// Client is dead, close connection
			slog.Warn("Client heartbeat timeout", "client_id", clientInfo.ID)
			conn.Close()
		}
	}
}

func (s *GatewayServer) metricsReporter() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	
	for {
		select {
		case <-s.shutdownChan:
			return
		case <-ticker.C:
			s.metrics.mu.RLock()
			slog.Info("Server metrics",
				"active_connections", s.metrics.ActiveConnections,
				"total_connections", s.metrics.TotalConnections,
				"total_messages", s.metrics.TotalMessages,
				"errors", s.metrics.Errors)
			s.metrics.mu.RUnlock()
		}
	}
}

// ========== SERVICE CONNECTION ==========

func (s *GatewayServer) connectToServices() error {
	for serviceName, endpoint := range s.config.ServiceEndpoints {
		client := &ServiceClient{
			Name:     serviceName,
			Endpoint: endpoint,
			Client:   &http.Client{Timeout: 10 * time.Second},
		}
		
		// Test connection
		resp, err := client.Client.Get(endpoint + "/health")
		if err != nil {
			slog.Warn("Service not available", "service", serviceName, "error", err)
		} else {
			resp.Body.Close()
			slog.Info("Connected to service", "service", serviceName, "endpoint", endpoint)
		}
		
		s.serviceClients[serviceName] = client
	}
	
	return nil
}

// ========== HTTP HANDLERS ==========

func (s *GatewayServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
}

func (s *GatewayServer) handleReadiness(w http.ResponseWriter, r *http.Request) {
	// Check if server is ready to accept traffic
	if s.redisClient == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"status": "not ready", "reason": "redis not connected"})
		return
	}
	
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	
	if err := s.redisClient.Ping(ctx).Err(); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"status": "not ready", "reason": "redis unavailable"})
		return
	}
	
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
}

func (s *GatewayServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.metrics.mu.RLock()
	defer s.metrics.mu.RUnlock()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.metrics)
}

func (s *GatewayServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.metrics.mu.RLock()
	status := map[string]interface{}{
		"active_connections": s.metrics.ActiveConnections,
		"total_connections":  s.metrics.TotalConnections,
		"total_messages":     s.metrics.TotalMessages,
		"uptime":             time.Now().Unix(),
		"version":            "1.0.0",
	}
	s.metrics.mu.RUnlock()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

func (s *GatewayServer) handleGetPlayers(w http.ResponseWriter, r *http.Request) {
	s.clientsMutex.RLock()
	defer s.clientsMutex.RUnlock()
	
	players := make([]*ClientInfo, 0, len(s.clients))
	for _, clientInfo := range s.clients {
		players = append(players, clientInfo)
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(players)
}

func (s *GatewayServer) handlePlayerInfo(w http.Response