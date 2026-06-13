// internal/api/router.go
package api

import (
	"net/http"
	"strings"

	"github.com/redis/go-redis/v9"
)

// RouterConfig holds configuration for the API router
type RouterConfig struct {
	RedisClient *redis.Client
	JWTSecret   string
	EnableCORS  bool
	RateLimit   int
}

// SetupRouter configures and returns all HTTP routes for the admin and game API
func SetupRouter(config *RouterConfig) http.Handler {
	// Initialize API handlers
	adminAPI := NewAdminAPI(config.RedisClient)
	shopAPI := NewShopAPI(config.RedisClient)
	
	// Create a new serve mux
	mux := http.NewServeMux()
	
	// ========== ADMIN ROUTES ==========
	// Moderation endpoints
	mux.HandleFunc("/admin/kick", withMiddleware(adminAPI.KickPlayer, config))
	mux.HandleFunc("/admin/ban", withMiddleware(adminAPI.BanPlayer, config))
	mux.HandleFunc("/admin/unban", withMiddleware(adminAPI.UnbanPlayer, config))
	mux.HandleFunc("/admin/mute", withMiddleware(adminAPI.MutePlayer, config))
	mux.HandleFunc("/admin/unmute", withMiddleware(adminAPI.UnmutePlayer, config))
	mux.HandleFunc("/admin/warn", withMiddleware(adminAPI.WarnPlayer, config))
	
	// Query endpoints
	mux.HandleFunc("/admin/player-info", withMiddleware(adminAPI.GetPlayerInfo, config))
	mux.HandleFunc("/admin/server-stats", withMiddleware(adminAPI.GetServerStats, config))
	mux.HandleFunc("/admin/ban-list", withMiddleware(adminAPI.GetBanList, config))
	mux.HandleFunc("/admin/logs", withMiddleware(adminAPI.GetAdminLogs, config))
	
	// Utility endpoints
	mux.HandleFunc("/admin/announce", withMiddleware(adminAPI.AnnounceToAll, config))
	mux.HandleFunc("/admin/clear-chat", withMiddleware(adminAPI.ClearChat, config))
	mux.HandleFunc("/admin/teleport", withMiddleware(adminAPI.TeleportPlayer, config))
	mux.HandleFunc("/admin/give-item", withMiddleware(adminAPI.GiveItem, config))
	
	// ========== SHOP ROUTES ==========
	// Public shop endpoints
	mux.HandleFunc("/shop/items", withMiddleware(shopAPI.ListItems, config))
	mux.HandleFunc("/shop/item", withMiddleware(shopAPI.GetItemDetails, config))
	mux.HandleFunc("/shop/buy", withMiddleware(shopAPI.BuyItem, config))
	mux.HandleFunc("/shop/sell", withMiddleware(shopAPI.SellItem, config))
	mux.HandleFunc("/shop/inventory", withMiddleware(shopAPI.GetInventory, config))
	mux.HandleFunc("/shop/currency", withMiddleware(shopAPI.GetCurrency, config))
	
	// Premium shop endpoints
	mux.HandleFunc("/shop/premium/items", withMiddleware(shopAPI.ListPremiumItems, config))
	mux.HandleFunc("/shop/premium/buy", withMiddleware(shopAPI.BuyPremiumItem, config))
	
	// ========== HEALTH & METRICS ==========
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/metrics", handleMetrics)
	mux.HandleFunc("/ready", handleReadiness)
	
	// ========== WEBSOCKET UPGRADE ==========
	// WebSocket endpoint for game connections
	mux.HandleFunc("/ws", handleWebSocketUpgrade)
	
	// ========== PLAYER ROUTES ==========
	mux.HandleFunc("/player/profile", withMiddleware(handlePlayerProfile, config))
	mux.HandleFunc("/player/leaderboard", withMiddleware(handleLeaderboard, config))
	mux.HandleFunc("/player/search", withMiddleware(handlePlayerSearch, config))
	
	// ========== GUILD ROUTES ==========
	mux.HandleFunc("/guild/create", withMiddleware(handleGuildCreate, config))
	mux.HandleFunc("/guild/invite", withMiddleware(handleGuildInvite, config))
	mux.HandleFunc("/guild/join", withMiddleware(handleGuildJoin, config))
	mux.HandleFunc("/guild/leave", withMiddleware(handleGuildLeave, config))
	mux.HandleFunc("/guild/info", withMiddleware(handleGuildInfo, config))
	mux.HandleFunc("/guild/members", withMiddleware(handleGuildMembers, config))
	
	// Apply global middleware chain
	handler := applyGlobalMiddleware(mux, config)
	
	return handler
}

// Middleware function type
type Middleware func(http.HandlerFunc) http.HandlerFunc

// withMiddleware applies middleware to a handler function
func withMiddleware(handler http.HandlerFunc, config *RouterConfig) http.HandlerFunc {
	// Chain middlewares in order
	middlewares := []Middleware{
		corsMiddleware,           // Enable CORS if configured
		loggingMiddleware,       // Log all requests
		rateLimitMiddleware,     // Apply rate limiting
		authMiddleware(config),  // Authenticate requests
		recoveryMiddleware,      // Recover from panics
	}
	
	// Apply each middleware
	result := handler
	for i := len(middlewares) - 1; i >= 0; i-- {
		result = middlewares[i](result)
	}
	
	return result
}

// applyGlobalMiddleware applies middleware that should run on every request
func applyGlobalMiddleware(handler http.Handler, config *RouterConfig) http.Handler {
	// Apply global middlewares
	handler = contentTypeMiddleware(handler)
	
	if config.EnableCORS {
		handler = globalCORSMiddleware(handler)
	}
	
	handler = requestIDMiddleware(handler)
	handler = compressionMiddleware(handler)
	handler = timeoutMiddleware(handler)
	
	return handler
}

// ========== MIDDLEWARE IMPLEMENTATIONS ==========

// authMiddleware validates JWT tokens for protected routes
func authMiddleware(config *RouterConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Check if route requires authentication
			if isPublicRoute(r.URL.Path) {
				next(w, r)
				return
			}
			
			// Extract token from Authorization header
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				http.Error(w, "Authorization header required", http.StatusUnauthorized)
				return
			}
			
			// Check Bearer token format
			tokenParts := strings.Split(authHeader, " ")
			if len(tokenParts) != 2 || tokenParts[0] != "Bearer" {
				http.Error(w, "Invalid authorization format", http.StatusUnauthorized)
				return
			}
			
			token := tokenParts[1]
			
			// Validate token with Redis/Supabase
			ctx := r.Context()
			userID, err := config.RedisClient.Get(ctx, "token:"+token).Result()
			if err != nil {
				http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
				return
			}
			
			// Check if user is banned
			_, err = config.RedisClient.Get(ctx, "ban:"+userID).Result()
			if err == nil {
				http.Error(w, "User is banned", http.StatusForbidden)
				return
			}
			
			// Add user ID to request context
			ctx = contextWithUserID(ctx, userID)
			next(w, r.WithContext(ctx))
		}
	}
}

// corsMiddleware enables Cross-Origin Resource Sharing
func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Max-Age", "3600")
		
		// Handle preflight requests
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		
		next(w, r)
	}
}

// globalCORSMiddleware applies CORS headers to all responses
func globalCORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		
		next.ServeHTTP(w, r)
	})
}

// loggingMiddleware logs all HTTP requests
func loggingMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Log request start
		slog.Info("Incoming request",
			"method", r.Method,
			"path", r.URL.Path,
			"remote_addr", r.RemoteAddr,
			"user_agent", r.UserAgent(),
		)
		
		// Create response wrapper to capture status code
		rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		
		// Process request
		next(rw, r)
		
		// Log request completion
		slog.Info("Request completed",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.statusCode,
			"duration_ms", rw.duration.Milliseconds(),
		)
	}
}

// rateLimitMiddleware prevents abuse by limiting request rates
func rateLimitMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Get client IP
		clientIP := getClientIP(r)
		
		// Check rate limit in Redis
		ctx := r.Context()
		key := "ratelimit:" + clientIP + ":" + r.URL.Path
		
		count, err := redisClient.Incr(ctx, key).Result()
		if err != nil {
			// If Redis fails, allow the request (fail open)
			next(w, r)
			return
		}
		
		// Set expiration on first request
		if count == 1 {
			redisClient.Expire(ctx, key, time.Minute)
		}
		
		// Check if rate limit exceeded (100 requests per minute)
		if count > 100 {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		
		// Add rate limit headers
		w.Header().Set("X-RateLimit-Limit", "100")
		w.Header().Set("X-RateLimit-Remaining", string(100-count))
		w.Header().Set("X-RateLimit-Reset", "60")
		
		next(w, r)
	}
}

// recoveryMiddleware recovers from panics and returns a 500 error
func recoveryMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				slog.Error("Panic recovered",
					"error", err,
					"path", r.URL.Path,
					"method", r.Method,
				)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
			}
		}()
		
		next(w, r)
	}
}

// contentTypeMiddleware ensures JSON content type for API responses
func contentTypeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only add JSON content type for API routes
		if strings.HasPrefix(r.URL.Path, "/api/") || 
		   strings.HasPrefix(r.URL.Path, "/admin/") || 
		   strings.HasPrefix(r.URL.Path, "/shop/") {
			w.Header().Set("Content-Type", "application/json")
		}
		
		next.ServeHTTP(w, r)
	})
}

// requestIDMiddleware adds a unique ID to each request for tracing
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Generate or extract request ID
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = generateRequestID()
		}
		
		// Add to response headers
		w.Header().Set("X-Request-ID", requestID)
		
		// Add to request context
		ctx := contextWithRequestID(r.Context(), requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// compressionMiddleware enables gzip compression for responses
func compressionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check if client accepts gzip encoding
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			defer gz.Close()
			w = &gzipResponseWriter{ResponseWriter: w, Writer: gz}
		}
		
		next.ServeHTTP(w, r)
	})
}

// timeoutMiddleware applies a timeout to all requests
func timeoutMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Set 30 second timeout for all API requests
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		
		// Create done channel
		done := make(chan bool)
		
		go func() {
			next.ServeHTTP(w, r.WithContext(ctx))
			done <- true
		}()
		
		select {
		case <-done:
			return
		case <-ctx.Done():
			http.Error(w, "Request timeout", http.StatusGatewayTimeout)
			return
		}
	})
}

// ========== HELPER HANDLERS ==========

// handleHealth returns the health status of the service
func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"healthy","timestamp":` + string(time.Now().Unix()) + `}`))
}

// handleMetrics returns Prometheus metrics
func handleMetrics(w http.ResponseWriter, r *http.Request) {
	// This would typically return Prometheus metrics
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`# HELP http_requests_total Total HTTP requests
# TYPE http_requests_total counter
http_requests_total 1000
`))
}

// handleReadiness returns the readiness status
func handleReadiness(w http.ResponseWriter, r *http.Request) {
	// Check if service is ready to accept traffic
	ctx := r.Context()
	
	// Check Redis connection
	if err := redisClient.Ping(ctx).Err(); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"status":"unready","reason":"redis_unavailable"}`))
		return
	}
	
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ready"}`))
}

// handleWebSocketUpgrade upgrades HTTP to WebSocket connection
func handleWebSocketUpgrade(w http.ResponseWriter, r *http.Request) {
	// This is handled by the gateway service
	// The actual WebSocket upgrade is done there
	http.Error(w, "WebSocket endpoint", http.StatusUpgradeRequired)
}

// handlePlayerProfile returns player profile information
func handlePlayerProfile(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context
	userID := getUserIDFromContext(r.Context())
	if userID == "" {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	
	// Fetch player profile from Redis/DB
	// This is a placeholder implementation
	response := map[string]interface{}{
		"user_id": userID,
		"username": "Player",
		"level": 1,
		"exp": 0,
	}
	
	json.NewEncoder(w).Encode(response)
}

// handleLeaderboard returns top players
func handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	// Fetch leaderboard from Redis sorted sets
	ctx := r.Context()
	
	// Get top 100 players by level
	players, err := redisClient.ZRevRangeWithScores(ctx, "leaderboard:level", 0, 99).Result()
	if err != nil {
		http.Error(w, "Failed to fetch leaderboard", http.StatusInternalServerError)
		return
	}
	
	json.NewEncoder(w).Encode(players)
}

// handlePlayerSearch searches for players by name
func handlePlayerSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "Search query required", http.StatusBadRequest)
		return
	}
	
	// Search for players (placeholder)
	results := []string{}
	
	json.NewEncoder(w).Encode(map[string]interface{}{
		"query": query,
		"results": results,
	})
}

// handleGuildCreate creates a new guild
func handleGuildCreate(w http.ResponseWriter, r *http.Request) {
	// Guild creation logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"message":"Guild created"}`))
}

// handleGuildInvite invites a player to a guild
func handleGuildInvite(w http.ResponseWriter, r *http.Request) {
	// Guild invitation logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"message":"Invite sent"}`))
}

// handleGuildJoin joins a guild
func handleGuildJoin(w http.ResponseWriter, r *http.Request) {
	// Guild join logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"message":"Joined guild"}`))
}

// handleGuildLeave leaves a guild
func handleGuildLeave(w http.ResponseWriter, r *http.Request) {
	// Guild leave logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"message":"Left guild"}`))
}

// handleGuildInfo returns guild information
func handleGuildInfo(w http.ResponseWriter, r *http.Request) {
	// Guild info logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"guild_id":"123","name":"Guild Name"}`))
}

// handleGuildMembers returns guild members list
func handleGuildMembers(w http.ResponseWriter, r *http.Request) {
	// Guild members logic
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"members":[]}`))
}

// ========== UTILITY FUNCTIONS ==========

// isPublicRoute checks if a route does not require authentication
func isPublicRoute(path string) bool {
	publicRoutes := []string{
		"/health",
		"/metrics",
		"/ready",
		"/ws",
		"/shop/items",  // Public item listing
		"/player/leaderboard", // Public leaderboard
	}
	
	for _, route := range publicRoutes {
		if strings.HasPrefix(path, route) {
			return true
		}
	}
	
	return false
}

// getClientIP extracts the client IP from the request
func getClientIP(r *http.Request) string {
	// Check for proxy headers
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ips := strings.Split(xff, ",")
		return strings.TrimSpace(ips[0])
	}
	
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	
	// Fall back to remote address
	ip := strings.Split(r.RemoteAddr, ":")[0]
	return ip
}

// generateRequestID creates a unique request identifier
func generateRequestID() string {
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), uuid.New().String())
}

// responseWriter wraps http.ResponseWriter to capture status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
	duration   time.Duration
	startTime  time.Time
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if rw.statusCode == 0 {
		rw.statusCode = http.StatusOK
	}
	return rw.ResponseWriter.Write(b)
}

// gzipResponseWriter wraps http.ResponseWriter for gzip compression
type gzipResponseWriter struct {
	http.ResponseWriter
	Writer io.Writer
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}

// Context key types
type contextKey string

const (
	userIDKey    contextKey = "user_id"
	requestIDKey contextKey = "request_id"
)

// contextWithUserID adds user ID to context
func contextWithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDKey, userID)
}

// getUserIDFromContext extracts user ID from context
func getUserIDFromContext(ctx context.Context) string {
	if userID, ok := ctx.Value(userIDKey).(string); ok {
		return userID
	}
	return ""
}

// contextWithRequestID adds request ID to context
func contextWithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID)
}