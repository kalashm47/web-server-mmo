// internal/auth/supabase_auth.go
package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
)

// SupabaseAuthClient handles authentication integration with Supabase GoTrue
type SupabaseAuthClient struct {
	supabaseURL     string
	supabaseAnonKey string
	supabaseRoleKey string
	redisClient     *redis.Client
	httpClient      *http.Client
}

// AuthConfig holds configuration for Supabase authentication
type AuthConfig struct {
	SupabaseURL     string
	SupabaseAnonKey string
	SupabaseRoleKey string
	RedisClient     *redis.Client
	HTTPTimeout     time.Duration
}

// User represents a Supabase user
type User struct {
	ID                string                 `json:"id"`
	Email             string                 `json:"email"`
	Username          string                 `json:"username"`
	Role              string                 `json:"role"`
	CreatedAt         time.Time              `json:"created_at"`
	LastSignInAt      time.Time              `json:"last_sign_in_at"`
	ConfirmedAt       time.Time              `json:"confirmed_at"`
	ConfirmationSentAt time.Time             `json:"confirmation_sent_at"`
	UserMetadata      map[string]interface{} `json:"user_metadata"`
	AppMetadata       map[string]interface{} `json:"app_metadata"`
	IsBanned          bool                   `json:"is_banned"`
}

// Session represents an authenticated session
type Session struct {
	AccessToken     string    `json:"access_token"`
	RefreshToken    string    `json:"refresh_token"`
	TokenType       string    `json:"token_type"`
	ExpiresIn       int       `json:"expires_in"`
	ExpiresAt       time.Time `json:"expires_at"`
	User            User      `json:"user"`
}

// LoginRequest represents a login request
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// RegisterRequest represents a registration request
type RegisterRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	Username  string `json:"username"`
	UserData  map[string]interface{} `json:"user_data"`
}

// TokenValidationResult represents the result of token validation
type TokenValidationResult struct {
	Valid      bool   `json:"valid"`
	UserID     string `json:"user_id"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	ExpiresAt  int64  `json:"expires_at"`
	Error      string `json:"error,omitempty"`
}

// NewSupabaseAuthClient creates a new Supabase authentication client
func NewSupabaseAuthClient(config *AuthConfig) (*SupabaseAuthClient, error) {
	if config.SupabaseURL == "" {
		return nil, errors.New("supabase URL is required")
	}
	
	if config.SupabaseAnonKey == "" {
		return nil, errors.New("supabase anon key is required")
	}
	
	if config.RedisClient == nil {
		return nil, errors.New("redis client is required")
	}
	
	if config.HTTPTimeout == 0 {
		config.HTTPTimeout = 10 * time.Second
	}
	
	return &SupabaseAuthClient{
		supabaseURL:     config.SupabaseURL,
		supabaseAnonKey: config.SupabaseAnonKey,
		supabaseRoleKey: config.SupabaseRoleKey,
		redisClient:     config.RedisClient,
		httpClient: &http.Client{
			Timeout: config.HTTPTimeout,
		},
	}, nil
}

// Login authenticates a user with email and password
func (c *SupabaseAuthClient) Login(ctx context.Context, email, password string) (*Session, error) {
	// Validate input
	if email == "" || password == "" {
		return nil, errors.New("email and password are required")
	}
	
	// Prepare request body
	reqBody := LoginRequest{
		Email:    email,
		Password: password,
	}
	
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/token?grant_type=password", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.supabaseAnonKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	// Parse response
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("login failed: %s - %s", resp.Status, string(body))
	}
	
	var session Session
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	// Set expiration time
	session.ExpiresAt = time.Now().Add(time.Duration(session.ExpiresIn) * time.Second)
	
	// Cache session in Redis
	if err := c.cacheSession(ctx, &session); err != nil {
		// Log error but don't fail the login
		fmt.Printf("Failed to cache session: %v\n", err)
	}
	
	// Cache user data
	if err := c.cacheUser(ctx, &session.User); err != nil {
		fmt.Printf("Failed to cache user: %v\n", err)
	}
	
	return &session, nil
}

// Register creates a new user account
func (c *SupabaseAuthClient) Register(ctx context.Context, req *RegisterRequest) (*User, error) {
	// Validate input
	if req.Email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}
	
	if req.Username == "" {
		return nil, errors.New("username is required")
	}
	
	// Prepare user metadata
	if req.UserData == nil {
		req.UserData = make(map[string]interface{})
	}
	req.UserData["username"] = req.Username
	
	// Prepare request body
	registerBody := map[string]interface{}{
		"email":        req.Email,
		"password":     req.Password,
		"data":         req.UserData,
	}
	
	jsonBody, err := json.Marshal(registerBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/signup", c.supabaseURL)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("apikey", c.supabaseAnonKey)
	
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	// Parse response
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("registration failed: %s - %s", resp.Status, string(body))
	}
	
	var result struct {
		User User `json:"user"`
	}
	
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	// Create player record in game database
	if err := c.createPlayerRecord(ctx, &result.User, req.Username); err != nil {
		// Log error but don't fail registration
		fmt.Printf("Failed to create player record: %v\n", err)
	}
	
	return &result.User, nil
}

// Logout invalidates a user's session
func (c *SupabaseAuthClient) Logout(ctx context.Context, accessToken string) error {
	if accessToken == "" {
		return errors.New("access token is required")
	}
	
	// Make request to Supabase logout endpoint
	url := fmt.Sprintf("%s/auth/v1/logout", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("apikey", c.supabaseAnonKey)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	// Clear cached session
	if err := c.clearSession(ctx, accessToken); err != nil {
		fmt.Printf("Failed to clear session cache: %v\n", err)
	}
	
	return nil
}

// ValidateToken validates a JWT token and returns user information
func (c *SupabaseAuthClient) ValidateToken(ctx context.Context, token string) (*TokenValidationResult, error) {
	if token == "" {
		return &TokenValidationResult{Valid: false, Error: "token is required"}, nil
	}
	
	// Check cache first
	cachedResult, err := c.getCachedTokenValidation(ctx, token)
	if err == nil && cachedResult != nil {
		return cachedResult, nil
	}
	
	// Make request to Supabase to validate token
	url := fmt.Sprintf("%s/auth/v1/user", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("apikey", c.supabaseAnonKey)
	req.Header.Set("Authorization", "Bearer "+token)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	result := &TokenValidationResult{}
	
	if resp.StatusCode != http.StatusOK {
		result.Valid = false
		result.Error = "invalid token"
		return result, nil
	}
	
	var user User
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	// Check if user is banned
	isBanned := c.isUserBanned(ctx, user.ID)
	
	result.Valid = !isBanned
	result.UserID = user.ID
	result.Email = user.Email
	result.Role = user.Role
	result.ExpiresAt = time.Now().Add(1 * time.Hour).Unix() // Token expiry from JWT
	
	if isBanned {
		result.Error = "user is banned"
	}
	
	// Cache validation result for 5 minutes
	c.cacheTokenValidation(ctx, token, result)
	
	return result, nil
}

// RefreshToken refreshes an expired access token
func (c *SupabaseAuthClient) RefreshToken(ctx context.Context, refreshToken string) (*Session, error) {
	if refreshToken == "" {
		return nil, errors.New("refresh token is required")
	}
	
	// Prepare request body
	reqBody := map[string]string{
		"refresh_token": refreshToken,
	}
	
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/token?grant_type=refresh_token", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.supabaseAnonKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("token refresh failed: %s - %s", resp.Status, string(body))
	}
	
	var session Session
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	// Update cache
	c.cacheSession(ctx, &session)
	
	return &session, nil
}

// GetUser retrieves user information by ID
func (c *SupabaseAuthClient) GetUser(ctx context.Context, userID string) (*User, error) {
	if userID == "" {
		return nil, errors.New("user ID is required")
	}
	
	// Check cache first
	cachedUser, err := c.getCachedUser(ctx, userID)
	if err == nil && cachedUser != nil {
		return cachedUser, nil
	}
	
	// Make request to Supabase admin API (requires service role key)
	if c.supabaseRoleKey == "" {
		return nil, errors.New("service role key not configured")
	}
	
	url := fmt.Sprintf("%s/auth/v1/admin/users/%s", c.supabaseURL, userID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("apikey", c.supabaseRoleKey)
	req.Header.Set("Authorization", "Bearer "+c.supabaseRoleKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get user: %s", resp.Status)
	}
	
	var user User
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	// Cache user
	c.cacheUser(ctx, &user)
	
	return &user, nil
}

// ChangePassword changes a user's password
func (c *SupabaseAuthClient) ChangePassword(ctx context.Context, accessToken, newPassword string) error {
	if accessToken == "" || newPassword == "" {
		return errors.New("access token and new password are required")
	}
	
	// Prepare request body
	reqBody := map[string]string{
		"password": newPassword,
	}
	
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/user", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "PUT", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.supabaseAnonKey)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("password change failed: %s - %s", resp.Status, string(body))
	}
	
	return nil
}

// ResetPassword sends a password reset email
func (c *SupabaseAuthClient) ResetPassword(ctx context.Context, email string) error {
	if email == "" {
		return errors.New("email is required")
	}
	
	// Prepare request body
	reqBody := map[string]string{
		"email": email,
	}
	
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/recover", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.supabaseAnonKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("password reset failed: %s - %s", resp.Status, string(body))
	}
	
	return nil
}

// BanUser bans a user from the game
func (c *SupabaseAuthClient) BanUser(ctx context.Context, userID string, reason string, duration time.Duration) error {
	if userID == "" {
		return errors.New("user ID is required")
	}
	
	// Store ban information in Redis
	banKey := "ban:" + userID
	banData := map[string]interface{}{
		"user_id":   userID,
		"reason":    reason,
		"duration":  duration.String(),
		"banned_at": time.Now().Unix(),
	}
	
	if duration > 0 {
		banData["expires_at"] = time.Now().Add(duration).Unix()
		c.redisClient.Set(ctx, banKey, banData, duration)
	} else {
		// Permanent ban
		c.redisClient.Set(ctx, banKey, banData, 0)
	}
	
	// Clear user's active sessions
	c.clearUserSessions(ctx, userID)
	
	return nil
}

// UnbanUser removes a ban from a user
func (c *SupabaseAuthClient) UnbanUser(ctx context.Context, userID string) error {
	if userID == "" {
		return errors.New("user ID is required")
	}
	
	banKey := "ban:" + userID
	return c.redisClient.Del(ctx, banKey).Err()
}

// IsUserBanned checks if a user is banned
func (c *SupabaseAuthClient) isUserBanned(ctx context.Context, userID string) bool {
	_, err := c.redisClient.Get(ctx, "ban:"+userID).Result()
	return err == nil
}

// ========== CACHE HELPER FUNCTIONS ==========

// cacheSession stores a session in Redis
func (c *SupabaseAuthClient) cacheSession(ctx context.Context, session *Session) error {
	// Store token to user mapping
	tokenKey := "token:" + session.AccessToken
	sessionData := map[string]interface{}{
		"user_id":       session.User.ID,
		"email":         session.User.Email,
		"expires_at":    session.ExpiresAt.Unix(),
		"refresh_token": session.RefreshToken,
	}
	
	sessionJSON, err := json.Marshal(sessionData)
	if err != nil {
		return err
	}
	
	ttl := time.Until(session.ExpiresAt)
	err = c.redisClient.Set(ctx, tokenKey, sessionJSON, ttl).Err()
	if err != nil {
		return err
	}
	
	// Store user to token mapping
	userTokenKey := "user:token:" + session.User.ID
	err = c.redisClient.Set(ctx, userTokenKey, session.AccessToken, ttl).Err()
	
	return err
}

// clearSession removes a session from cache
func (c *SupabaseAuthClient) clearSession(ctx context.Context, accessToken string) error {
	tokenKey := "token:" + accessToken
	
	// Get user ID before deleting
	sessionData, err := c.redisClient.Get(ctx, tokenKey).Result()
	if err == nil {
		var data map[string]interface{}
		if json.Unmarshal([]byte(sessionData), &data) == nil {
			if userID, ok := data["user_id"].(string); ok {
				userTokenKey := "user:token:" + userID
				c.redisClient.Del(ctx, userTokenKey)
			}
		}
	}
	
	return c.redisClient.Del(ctx, tokenKey).Err()
}

// clearUserSessions removes all sessions for a user
func (c *SupabaseAuthClient) clearUserSessions(ctx context.Context, userID string) error {
	userTokenKey := "user:token:" + userID
	
	// Get user's access token
	accessToken, err := c.redisClient.Get(ctx, userTokenKey).Result()
	if err == nil && accessToken != "" {
		tokenKey := "token:" + accessToken
		c.redisClient.Del(ctx, tokenKey)
	}
	
	return c.redisClient.Del(ctx, userTokenKey).Err()
}

// cacheUser stores user information in Redis
func (c *SupabaseAuthClient) cacheUser(ctx context.Context, user *User) error {
	userKey := "user:" + user.ID
	userJSON, err := json.Marshal(user)
	if err != nil {
		return err
	}
	
	// Cache for 1 hour
	return c.redisClient.Set(ctx, userKey, userJSON, 1*time.Hour).Err()
}

// getCachedUser retrieves cached user information
func (c *SupabaseAuthClient) getCachedUser(ctx context.Context, userID string) (*User, error) {
	userKey := "user:" + userID
	userData, err := c.redisClient.Get(ctx, userKey).Result()
	if err != nil {
		return nil, err
	}
	
	var user User
	if err := json.Unmarshal([]byte(userData), &user); err != nil {
		return nil, err
	}
	
	return &user, nil
}

// cacheTokenValidation stores token validation result
func (c *SupabaseAuthClient) cacheTokenValidation(ctx context.Context, token string, result *TokenValidationResult) {
	tokenKey := "token:validation:" + token
	resultJSON, _ := json.Marshal(result)
	c.redisClient.Set(ctx, tokenKey, resultJSON, 5*time.Minute)
}

// getCachedTokenValidation retrieves cached token validation result
func (c *SupabaseAuthClient) getCachedTokenValidation(ctx context.Context, token string) (*TokenValidationResult, error) {
	tokenKey := "token:validation:" + token
	data, err := c.redisClient.Get(ctx, tokenKey).Result()
	if err != nil {
		return nil, err
	}
	
	var result TokenValidationResult
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	
	return &result, nil
}

// createPlayerRecord creates a player record in the game database
func (c *SupabaseAuthClient) createPlayerRecord(ctx context.Context, user *User, username string) error {
	// This would typically insert into PostgreSQL
	// For now, just store in Redis
	playerKey := "player:" + user.ID
	playerData := map[string]interface{}{
		"id":         user.ID,
		"username":   username,
		"email":      user.Email,
		"level":      1,
		"exp":        0,
		"created_at": time.Now().Unix(),
	}
	
	playerJSON, err := json.Marshal(playerData)
	if err != nil {
		return err
	}
	
	return c.redisClient.Set(ctx, playerKey, playerJSON, 0).Err()
}

// GetSessionFromToken retrieves session information from a token
func (c *SupabaseAuthClient) GetSessionFromToken(ctx context.Context, token string) (map[string]interface{}, error) {
	tokenKey := "token:" + token
	sessionData, err := c.redisClient.Get(ctx, tokenKey).Result()
	if err != nil {
		return nil, err
	}
	
	var session map[string]interface{}
	if err := json.Unmarshal([]byte(sessionData), &session); err != nil {
		return nil, err
	}
	
	return session, nil
}

// VerifyEmail sends a verification email to the user
func (c *SupabaseAuthClient) VerifyEmail(ctx context.Context, email string) error {
	if email == "" {
		return errors.New("email is required")
	}
	
	// Prepare request body
	reqBody := map[string]string{
		"email": email,
	}
	
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}
	
	// Make request to Supabase
	url := fmt.Sprintf("%s/auth/v1/verify", c.supabaseURL)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.supabaseAnonKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("verification email failed: %s - %s", resp.Status, string(body))
	}
	
	return nil
}

// GetUserByEmail retrieves a user by their email address
func (c *SupabaseAuthClient) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	if email == "" {
		return nil, errors.New("email is required")
	}
	
	// This requires admin access
	if c.supabaseRoleKey == "" {
		return nil, errors.New("service role key not configured")
	}
	
	url := fmt.Sprintf("%s/auth/v1/admin/users?email=%s", c.supabaseURL, email)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	req.Header.Set("apikey", c.supabaseRoleKey)
	req.Header.Set("Authorization", "Bearer "+c.supabaseRoleKey)
	
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get user: %s", resp.Status)
	}
	
	var users []User
	if err := json.NewDecoder(resp.Body).Decode(&users); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	
	if len(users) == 0 {
		return nil, errors.New("user not found")
	}
	
	return &users[0], nil
}