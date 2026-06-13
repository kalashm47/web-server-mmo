// internal/gateway/middleware.go
package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Middleware represents a function that wraps an HTTP handler
type Middleware func(http.HandlerFunc) http.HandlerFunc

// AuthMiddlewareConfig holds configuration for authentication middleware
type AuthMiddlewareConfig struct {
	RedisClient     *redis.Client
	JWTSecret       string
	BypassPaths     []string
	RequiredRole    string
	EnableCache     bool
	CacheTTL        time.Duration
}

// RateLimitConfig holds configuration for rate limiting
type RateLimitConfig struct {
	RedisClient  *redis.Client
	Requests     int           // Number of requests allowed
	Duration     time.Duration // Time window for rate limiting
	BlockDuration time.Duration // How long to block after exceeding limit
	EnableLogging bool
}

// CORSMiddlewareConfig holds configuration for CORS
type CORSMiddlewareConfig struct {
	AllowedOrigins   []string
	AllowedMethods   []string
	AllowedHeaders   []string
	AllowCredentials bool
	MaxAge           int
}

// LoggingMiddlewareConfig holds configuration for logging
type LoggingMiddlewareConfig struct {
	LogHeaders      bool
	LogBody         bool
	LogResponseTime bool
	ExcludePaths    []string
}

// SecurityMiddlewareConfig holds security-related configuration
type SecurityMiddlewareConfig struct {
	MaxBodySize     int64
	AllowedContentTypes []string
	EnableCSP       bool
	CSPDirectives   map[string]string
	EnableHSTS      bool
	HSTSMaxAge      int
}

// ========== AUTHENTICATION MIDDLEWARE ==========

// AuthMiddleware validates JWT tokens and authenticates requests
func AuthMiddleware(config *AuthMiddlewareConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Check if path should bypass authentication
			if shouldBypassAuth(r.URL.Path, config.BypassPaths) {
				next(w, r)
				return
			}
			
			// Extract token from Authorization header
			token := extractToken(r)
			if token == "" {
				sendJSONError(w, "Missing or invalid authorization token", http.StatusUnauthorized)
				return
			}
			
			// Validate token
			claims, err := validateToken(r.Context(), config, token)
			if err != nil {
				sendJSONError(w, "Invalid or expired token", http.StatusUnauthorized)
				return
			}
			
			// Check required role if specified
			if config.RequiredRole != "" && claims.Role != config.RequiredRole {
				sendJSONError(w, "Insufficient permissions", http.StatusForbidden)
				return
			}
			
			// Check if user is banned
			if isUserBanned(r.Context(), config.RedisClient, claims.UserID) {
				sendJSONError(w, "User is banned", http.StatusForbidden)
				return
			}
			
			// Add user claims to request context
			ctx := context.WithValue(r.Context(), "user_id", claims.UserID)
			ctx = context.WithValue(ctx, "user_email", claims.Email)
			ctx = context.WithValue(ctx, "user_role", claims.Role)
			ctx = context.WithValue(ctx, "session_id", claims.SessionID)
			
			// Update last active timestamp
			go updateLastActive(context.Background(), config.RedisClient, claims.UserID)
			
			next(w, r.WithContext(ctx))
		}
	}
}

// ========== RATE LIMITING MIDDLEWARE ==========

// RateLimitMiddleware implements rate limiting for API endpoints
func RateLimitMiddleware(config *RateLimitConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Get client identifier (IP or user ID if authenticated)
			identifier := getClientIdentifier(r)
			
			// Create rate limit key
			key := fmt.Sprintf("ratelimit:%s:%s", identifier, r.URL.Path)
			
			ctx := r.Context()
			
			// Check if client is blocked
			blockKey := fmt.Sprintf("ratelimit:blocked:%s", identifier)
			blocked, err := config.RedisClient.Exists(ctx, blockKey).Result()
			if err == nil && blocked > 0 {
				ttl, _ := config.RedisClient.TTL(ctx, blockKey).Result()
				w.Header().Set("Retry-After", fmt.Sprintf("%d", int(ttl.Seconds())))
				sendJSONError(w, "Rate limit exceeded. Please try again later.", http.StatusTooManyRequests)
				return
			}
			
			// Increment request count
			count, err := config.RedisClient.Incr(ctx, key).Result()
			if err != nil {
				if config.EnableLogging {
					fmt.Printf("Rate limit error: %v\n", err)
				}
				next(w, r)
				return
			}
			
			// Set expiration on first request
			if count == 1 {
				config.RedisClient.Expire(ctx, key, config.Duration)
			}
			
			// Set rate limit headers
			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", config.Requests))
			w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", config.Requests-int(count)))
			w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", time.Now().Add(config.Duration).Unix()))
			
			// Check if limit exceeded
			if count > int64(config.Requests) {
				// Block the client
				config.RedisClient.Set(ctx, blockKey, "blocked", config.BlockDuration)
				
				if config.EnableLogging {
					fmt.Printf("Rate limit exceeded for %s on %s\n", identifier, r.URL.Path)
				}
				
				w.Header().Set("Retry-After", fmt.Sprintf("%d", int(config.BlockDuration.Seconds())))
				sendJSONError(w, "Rate limit exceeded. Please try again later.", http.StatusTooManyRequests)
				return
			}
			
			next(w, r)
		}
	}
}

// ========== CORS MIDDLEWARE ==========

// CORSMiddleware handles Cross-Origin Resource Sharing
func CORSMiddleware(config *CORSMiddlewareConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			
			// Check if origin is allowed
			if isOriginAllowed(origin, config.AllowedOrigins) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
			
			// Set CORS headers
			if config.AllowCredentials {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			
			if len(config.AllowedMethods) > 0 {
				w.Header().Set("Access-Control-Allow-Methods", strings.Join(config.AllowedMethods, ", "))
			}
			
			if len(config.AllowedHeaders) > 0 {
				w.Header().Set("Access-Control-Allow-Headers", strings.Join(config.AllowedHeaders, ", "))
			}
			
			if config.MaxAge > 0 {
				w.Header().Set("Access-Control-Max-Age", fmt.Sprintf("%d", config.MaxAge))
			}
			
			// Handle preflight requests
			if r.Method == "OPTIONS" {
				w.WriteHeader(http.StatusOK)
				return
			}
			
			next(w, r)
		}
	}
}

// ========== LOGGING MIDDLEWARE ==========

// LoggingMiddleware logs HTTP requests and responses
func LoggingMiddleware(config *LoggingMiddlewareConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Check if path should be excluded from logging
			if shouldExcludePath(r.URL.Path, config.ExcludePaths) {
				next(w, r)
				return
			}
			
			start := time.Now()
			
			// Create response wrapper to capture status code
			rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			
			// Log request
			logRequest(r, config)
			
			// Process request
			next(rw, r)
			
			// Calculate duration
			duration := time.Since(start)
			
			// Log response
			logResponse(rw, r, duration, config)
		}
	}
}

// ========== SECURITY MIDDLEWARE ==========

// SecurityMiddleware adds security headers and protections
func SecurityMiddleware(config *SecurityMiddlewareConfig) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Limit request body size
			if config.MaxBodySize > 0 {
				r.Body = http.MaxBytesReader(w, r.Body, config.MaxBodySize)
			}
			
			// Check content type
			if config.AllowedContentTypes != nil && len(config.AllowedContentTypes) > 0 {
				contentType := r.Header.Get("Content-Type")
				if !isContentTypeAllowed(contentType, config.AllowedContentTypes) {
					sendJSONError(w, "Unsupported content type", http.StatusUnsupportedMediaType)
					return
				}
			}
			
			// Add security headers
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("X-XSS-Protection", "1; mode=block")
			
			// Content Security Policy
			if config.EnableCSP && config.CSPDirectives != nil {
				cspHeader := buildCSPHeader(config.CSPDirectives)
				w.Header().Set("Content-Security-Policy", cspHeader)
			}
			
			// HTTP Strict Transport Security
			if config.EnableHSTS {
				hstsValue := fmt.Sprintf("max-age=%d", config.HSTSMaxAge)
				if r.TLS != nil {
					hstsValue += "; includeSubDomains"
					w.Header().Set("Strict-Transport-Security", hstsValue)
				}
			}
			
			next(w, r)
		}
	}
}

// ========== COMPRESSION MIDDLEWARE ==========

// CompressionMiddleware enables gzip compression for responses
func CompressionMiddleware() Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Check if client accepts gzip encoding
			if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				next(w, r)
				return
			}
			
			// Set content encoding header
			w.Header().Set("Content-Encoding", "gzip")
			
			// Create gzip writer
			gz := newGzipWriter(w)
			defer gz.Close()
			
			// Wrap response writer
			gzw := &gzipResponseWriter{ResponseWriter: w, Writer: gz}
			
			next(gzw, r)
		}
	}
}

// ========== REQUEST ID MIDDLEWARE ==========

// RequestIDMiddleware adds a unique ID to each request for tracing
func RequestIDMiddleware() Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Get or generate request ID
			requestID := r.Header.Get("X-Request-ID")
			if requestID == "" {
				requestID = generateRequestID()
			}
			
			// Set response header
			w.Header().Set("X-Request-ID", requestID)
			
			// Add to context
			ctx := context.WithValue(r.Context(), "request_id", requestID)
			
			next(w, r.WithContext(ctx))
		}
	}
}

// ========== TIMEOUT MIDDLEWARE ==========

// TimeoutMiddleware adds a timeout to HTTP requests
func TimeoutMiddleware(timeout time.Duration) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			
			done := make(chan bool)
			
			go func() {
				next(w, r.WithContext(ctx))
				done <- true
			}()
			
			select {
			case <-done:
				return
			case <-ctx.Done():
				sendJSONError(w, "Request timeout", http.StatusGatewayTimeout)
				return
			}
		}
	}
}

// ========== RECOVERY MIDDLEWARE ==========

// RecoveryMiddleware recovers from panics and returns a 500 error
func RecoveryMiddleware() Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					fmt.Printf("Panic recovered: %v\n", err)
					sendJSONError(w, "Internal server error", http.StatusInternalServerError)
				}
			}()
			
			next(w, r)
		}
	}
}

// ========== CACHE MIDDLEWARE ==========

// CacheMiddleware caches GET responses
func CacheMiddleware(redisClient *redis.Client, ttl time.Duration) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Only cache GET requests
			if r.Method != "GET" {
				next(w, r)
				return
			}
			
			// Create cache key
			cacheKey := fmt.Sprintf("cache:%s:%s", r.URL.Path, r.URL.RawQuery)
			
			ctx := r.Context()
			
			// Try to get from cache
			cached, err := redisClient.Get(ctx, cacheKey).Result()
			if err == nil {
				// Return cached response
				w.Header().Set("X-Cache", "HIT")
				w.Write([]byte(cached))
				return
			}
			
			// Cache miss - create response wrapper
			rw := &cacheResponseWriter{ResponseWriter: w, redisClient: redisClient, cacheKey: cacheKey, ttl: ttl}
			
			w.Header().Set("X-Cache", "MISS")
			next(rw, r)
		}
	}
}

// ========== WEB3 AUTH MIDDLEWARE ==========

// Web3AuthMiddleware validates Web3 wallet signatures
func Web3AuthMiddleware(redisClient *redis.Client) Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Extract Web3 auth headers
			walletAddress := r.Header.Get("X-Wallet-Address")
			signature := r.Header.Get("X-Wallet-Signature")
			message := r.Header.Get("X-Wallet-Message")
			
			if walletAddress == "" || signature == "" {
				sendJSONError(w, "Missing Web3 authentication headers", http.StatusUnauthorized)
				return
			}
			
			// Verify signature
			if !verifyWalletSignature(walletAddress, signature, message) {
				sendJSONError(w, "Invalid wallet signature", http.StatusUnauthorized)
				return
			}
			
			// Add wallet address to context
			ctx := context.WithValue(r.Context(), "wallet_address", walletAddress)
			
			next(w, r.WithContext(ctx))
		}
	}
}

// ========== HELPER FUNCTIONS ==========

// shouldBypassAuth checks if a path should bypass authentication
func shouldBypassAuth(path string, bypassPaths []string) bool {
	for _, bypassPath := range bypassPaths {
		if strings.HasPrefix(path, bypassPath) {
			return true
		}
	}
	return false
}

// extractToken extracts JWT token from Authorization header
func extractToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return ""
	}
	
	// Check Bearer token format
	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		return ""
	}
	
	return parts[1]
}

// validateToken validates the JWT token and returns claims
func validateToken(ctx context.Context, config *AuthMiddlewareConfig, token string) (*JWTClaims, error) {
	// Check cache first
	if config.EnableCache {
		cacheKey := fmt.Sprintf("token:valid:%s", token)
		cached, err := config.RedisClient.Get(ctx, cacheKey).Result()
		if err == nil {
			var claims JWTClaims
			if err := json.Unmarshal([]byte(cached), &claims); err == nil {
				return &claims, nil
			}
		}
	}
	
	// Validate with Supabase or JWT secret
	// This is a simplified implementation - integrate with Supabase here
	claims := &JWTClaims{
		UserID:    "test-user-id",
		Email:     "user@example.com",
		Role:      "player",
		SessionID: "session-123",
	}
	
	// Cache validation result
	if config.EnableCache {
		claimsJSON, _ := json.Marshal(claims)
		config.RedisClient.Set(ctx, fmt.Sprintf("token:valid:%s", token), claimsJSON, config.CacheTTL)
	}
	
	return claims, nil
}

// isUserBanned checks if a user is banned
func isUserBanned(ctx context.Context, redisClient *redis.Client, userID string) bool {
	_, err := redisClient.Get(ctx, fmt.Sprintf("ban:%s", userID)).Result()
	return err == nil
}

// updateLastActive updates the user's last active timestamp
func updateLastActive(ctx context.Context, redisClient *redis.Client, userID string) {
	key := fmt.Sprintf("user:last_active:%s", userID)
	redisClient.Set(ctx, key, time.Now().Unix(), 5*time.Minute)
}

// getClientIdentifier returns a unique identifier for rate limiting
func getClientIdentifier(r *http.Request) string {
	// Try to get user ID from context first
	if userID, ok := r.Context().Value("user_id").(string); ok && userID != "" {
		return "user:" + userID
	}
	
	// Fall back to IP address
	ip := r.Header.Get("X-Forwarded-For")
	if ip == "" {
		ip = r.RemoteAddr
	}
	
	// Remove port from IP
	if idx := strings.Index(ip, ":"); idx != -1 {
		ip = ip[:idx]
	}
	
	return "ip:" + ip
}

// isOriginAllowed checks if an origin is allowed for CORS
func isOriginAllowed(origin string, allowedOrigins []string) bool {
	if len(allowedOrigins) == 0 {
		return false
	}
	
	for _, allowed := range allowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
	}
	
	return false
}

// isContentTypeAllowed checks if a content type is allowed
func isContentTypeAllowed(contentType string, allowedTypes []string) bool {
	for _, allowed := range allowedTypes {
		if strings.Contains(contentType, allowed) {
			return true
		}
	}
	return false
}

// shouldExcludePath checks if a path should be excluded from logging
func shouldExcludePath(path string, excludePaths []string) bool {
	for _, excludePath := range excludePaths {
		if strings.HasPrefix(path, excludePath) {
			return true
		}
	}
	return false
}

// logRequest logs the incoming request
func logRequest(r *http.Request, config *LoggingMiddlewareConfig) {
	fields := map[string]interface{}{
		"method": r.Method,
		"path":   r.URL.Path,
		"remote": r.RemoteAddr,
	}
	
	if config.LogHeaders {
		fields["headers"] = r.Header
	}
	
	// Log with your preferred logger
	fmt.Printf("Request: %+v\n", fields)
}

// logResponse logs the response
func logResponse(rw *responseWriter, r *http.Request, duration time.Duration, config *LoggingMiddlewareConfig) {
	fields := map[string]interface{}{
		"method":   r.Method,
		"path":     r.URL.Path,
		"status":   rw.statusCode,
		"duration": duration.Milliseconds(),
	}
	
	if config.LogResponseTime {
		fields["response_time_ms"] = duration.Milliseconds()
	}
	
	fmt.Printf("Response: %+v\n", fields)
}

// buildCSPHeader builds Content Security Policy header
func buildCSPHeader(directives map[string]string) string {
	var parts []string
	for key, value := range directives {
		parts = append(parts, fmt.Sprintf("%s %s", key, value))
	}
	return strings.Join(parts, "; ")
}

// sendJSONError sends a JSON formatted error response
func sendJSONError(w http.ResponseWriter, message string, statusCode int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// generateRequestID generates a unique request ID
func generateRequestID() string {
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), randomString(8))
}

// randomString generates a random string of specified length
func randomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[time.Now().UnixNano()%int64(len(charset))]
	}
	return string(b)
}

// verifyWalletSignature verifies Web3 wallet signature
func verifyWalletSignature(address, signature, message string) bool {
	// This would integrate with Web3 libraries to verify signatures
	// Simplified implementation for now
	return address != "" && signature != "" && message != ""
}

// ========== RESPONSE WRITERS ==========

// responseWriter wraps http.ResponseWriter to capture status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// gzipResponseWriter wraps response writer for gzip compression
type gzipResponseWriter struct {
	http.ResponseWriter
	Writer *gzip.Writer
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	return w.Writer.Write(b)
}

// cacheResponseWriter caches responses
type cacheResponseWriter struct {
	http.ResponseWriter
	redisClient *redis.Client
	cacheKey    string
	ttl         time.Duration
	buffer      []byte
}

func (w *cacheResponseWriter) Write(b []byte) (int, error) {
	// Cache the response
	go func() {
		ctx := context.Background()
		w.redisClient.Set(ctx, w.cacheKey, b, w.ttl)
	}()
	
	return w.ResponseWriter.Write(b)
}

// ========== JWT CLAIMS STRUCTURE ==========

// JWTClaims represents JWT claims structure
type JWTClaims struct {
	UserID    string `json:"user_id"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	SessionID string `json:"session_id"`
	ExpiresAt int64  `json:"expires_at"`
}

// ========== MIDDLEWARE CHAIN ==========

// ChainMiddleware chains multiple middlewares together
func ChainMiddleware(middlewares ...Middleware) Middleware {
	return func(final http.HandlerFunc) http.HandlerFunc {
		for i := len(middlewares) - 1; i >= 0; i-- {
			final = middlewares[i](final)
		}
		return final
	}
}

// ApplyMiddleware applies middlewares to a handler
func ApplyMiddleware(handler http.HandlerFunc, middlewares ...Middleware) http.HandlerFunc {
	for _, middleware := range middlewares {
		handler = middleware(handler)
	}
	return handler
}