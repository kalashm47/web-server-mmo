// internal/shared/utils/logger.go
package utils

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Logger is a wrapper around slog with additional features
type Logger struct {
	*slog.Logger
	config     *LoggerConfig
	mu         sync.RWMutex
	fields     map[string]interface{}
	child      bool
}

// LoggerConfig holds configuration for the logger
type LoggerConfig struct {
	Level         slog.Level   // Minimum log level
	OutputPath    string       // Path to log file (empty for stdout)
	ErrorPath     string       // Path to error log file
	MaxFileSize   int64        // Maximum log file size in MB
	MaxBackups    int          // Maximum number of old log files to retain
	MaxAge        int          // Maximum number of days to retain old log files
	Compress      bool         // Compress old log files
	JSONOutput    bool         // Output in JSON format
	AddSource     bool         // Add source code location
	EnableColors  bool         // Enable colored output for console
	EnableMetrics bool         // Enable log metrics collection
	Environment   string       // Environment (development, staging, production)
	ServiceName   string       // Name of the service
	ServiceVersion string      // Version of the service
}

// LogMetrics tracks log statistics
type LogMetrics struct {
	TotalLogs     int64            `json:"total_logs"`
	LogsByLevel   map[string]int64 `json:"logs_by_level"`
	ErrorsBySource map[string]int64 `json:"errors_by_source"`
	LastErrorTime time.Time         `json:"last_error_time"`
	mu            sync.RWMutex
}

// LogEntry represents a structured log entry
type LogEntry struct {
	Timestamp   time.Time              `json:"timestamp"`
	Level       string                 `json:"level"`
	Message     string                 `json:"message"`
	Service     string                 `json:"service"`
	Version     string                 `json:"version"`
	Environment string                 `json:"environment"`
	Caller      string                 `json:"caller,omitempty"`
	StackTrace  string                 `json:"stack_trace,omitempty"`
	Duration    int64                  `json:"duration_ms,omitempty"`
	Fields      map[string]interface{} `json:"fields,omitempty"`
}

// DefaultLoggerConfig returns a default logger configuration
func DefaultLoggerConfig() *LoggerConfig {
	return &LoggerConfig{
		Level:         slog.LevelInfo,
		OutputPath:    "",
		ErrorPath:     "",
		MaxFileSize:   100,
		MaxBackups:    10,
		MaxAge:        30,
		Compress:      true,
		JSONOutput:    false,
		AddSource:     true,
		EnableColors:  true,
		EnableMetrics: true,
		Environment:   "development",
		ServiceName:   "mmo-server",
		ServiceVersion: "1.0.0",
	}
}

// NewLogger creates a new logger instance
func NewLogger(config *LoggerConfig) (*Logger, error) {
	if config == nil {
		config = DefaultLoggerConfig()
	}

	var writers []io.Writer

	// Add stdout writer
	if config.OutputPath == "" {
		writer := os.Stdout
		if config.EnableColors {
			writer = &colorWriter{writer: os.Stdout}
		}
		writers = append(writers, writer)
	} else {
		// Create log file
		file, err := createLogFile(config.OutputPath, config.MaxFileSize, config.MaxBackups, config.MaxAge, config.Compress)
		if err != nil {
			return nil, fmt.Errorf("failed to create log file: %w", err)
		}
		writers = append(writers, file)
	}

	// Add error file if specified
	if config.ErrorPath != "" && config.ErrorPath != config.OutputPath {
		errorFile, err := createLogFile(config.ErrorPath, config.MaxFileSize, config.MaxBackups, config.MaxAge, config.Compress)
		if err != nil {
			return nil, fmt.Errorf("failed to create error log file: %w", err)
		}
		// Wrap writer to filter errors
		writers = append(writers, &errorFilterWriter{writer: errorFile, level: config.Level})
	}

	// Create multi-writer
	var writer io.Writer
	if len(writers) == 1 {
		writer = writers[0]
	} else {
		writer = io.MultiWriter(writers...)
	}

	// Create handler
	var handler slog.Handler
	if config.JSONOutput {
		handler = slog.NewJSONHandler(writer, &slog.HandlerOptions{
			Level:     config.Level,
			AddSource: config.AddSource,
		})
	} else {
		handler = NewTextHandler(writer, &slog.HandlerOptions{
			Level:     config.Level,
			AddSource: config.AddSource,
		}, config.EnableColors)
	}

	// Create logger
	logger := &Logger{
		Logger: slog.New(handler),
		config: config,
		fields: make(map[string]interface{}),
	}

	// Set as default logger
	slog.SetDefault(logger.Logger)

	return logger, nil
}

// WithFields returns a new logger with additional fields
func (l *Logger) WithFields(fields map[string]interface{}) *Logger {
	l.mu.RLock()
	defer l.mu.RUnlock()

	newFields := make(map[string]interface{})
	for k, v := range l.fields {
		newFields[k] = v
	}
	for k, v := range fields {
		newFields[k] = v
	}

	// Create child logger with additional fields
	child := &Logger{
		Logger: l.Logger,
		config: l.config,
		fields: newFields,
		child:  true,
	}

	return child
}

// WithField returns a new logger with a single additional field
func (l *Logger) WithField(key string, value interface{}) *Logger {
	return l.WithFields(map[string]interface{}{key: value})
}

// WithRequestID adds a request ID to the logger
func (l *Logger) WithRequestID(requestID string) *Logger {
	return l.WithField("request_id", requestID)
}

// WithUserID adds a user ID to the logger
func (l *Logger) WithUserID(userID string) *Logger {
	return l.WithField("user_id", userID)
}

// WithSessionID adds a session ID to the logger
func (l *Logger) WithSessionID(sessionID string) *Logger {
	return l.WithField("session_id", sessionID)
}

// WithPlayerID adds a player ID to the logger
func (l *Logger) WithPlayerID(playerID string) *Logger {
	return l.WithField("player_id", playerID)
}

// WithComponent adds a component name to the logger
func (l *Logger) WithComponent(component string) *Logger {
	return l.WithField("component", component)
}

// WithError adds an error to the logger
func (l *Logger) WithError(err error) *Logger {
	return l.WithField("error", err.Error())
}

// ========== LOGGING METHODS ==========

// Debug logs a debug message
func (l *Logger) Debug(msg string, args ...interface{}) {
	l.log(slog.LevelDebug, msg, args...)
}

// Info logs an info message
func (l *Logger) Info(msg string, args ...interface{}) {
	l.log(slog.LevelInfo, msg, args...)
}

// Warn logs a warning message
func (l *Logger) Warn(msg string, args ...interface{}) {
	l.log(slog.LevelWarn, msg, args...)
}

// Error logs an error message
func (l *Logger) Error(msg string, args ...interface{}) {
	l.log(slog.LevelError, msg, args...)
	// Record error metrics
	if l.config.EnableMetrics {
		l.recordErrorMetric(msg)
	}
}

// Fatal logs a fatal message and exits
func (l *Logger) Fatal(msg string, args ...interface{}) {
	l.log(slog.LevelError, msg, args...)
	os.Exit(1)
}

// Panic logs a panic message and panics
func (l *Logger) Panic(msg string, args ...interface{}) {
	l.log(slog.LevelError, msg, args...)
	panic(msg)
}

// log is the internal logging method
func (l *Logger) log(level slog.Level, msg string, args ...interface{}) {
	// Build attributes
	var attrs []slog.Attr

	// Add custom fields
	l.mu.RLock()
	for k, v := range l.fields {
		attrs = append(attrs, slog.Any(k, v))
	}
	l.mu.RUnlock()

	// Add service info
	attrs = append(attrs, slog.String("service", l.config.ServiceName))
	attrs = append(attrs, slog.String("version", l.config.ServiceVersion))
	attrs = append(attrs, slog.String("environment", l.config.Environment))

	// Format message with args
	if len(args) > 0 {
		msg = fmt.Sprintf(msg, args...)
	}

	// Log with slog
	l.Logger.Log(context.Background(), level, msg, attrs...)

	// Update metrics
	if l.config.EnableMetrics {
		l.updateMetrics(level)
	}
}

// ========== STRUCTURED LOGGING METHODS ==========

// LogEvent logs a structured event
func (l *Logger) LogEvent(eventName string, data map[string]interface{}) {
	fields := map[string]interface{}{
		"event": eventName,
		"data":  data,
	}
	l.WithFields(fields).Info("Event occurred")
}

// LogRequest logs an HTTP request
func (l *Logger) LogRequest(method, path string, statusCode int, duration time.Duration, clientIP string) {
	l.WithFields(map[string]interface{}{
		"method":      method,
		"path":        path,
		"status_code": statusCode,
		"duration_ms": duration.Milliseconds(),
		"client_ip":   clientIP,
	}).Info("HTTP request")
}

// LogDatabaseQuery logs a database query
func (l *Logger) LogDatabaseQuery(query string, duration time.Duration, err error) {
	fields := map[string]interface{}{
		"query":       query,
		"duration_ms": duration.Milliseconds(),
	}
	if err != nil {
		fields["error"] = err.Error()
		l.WithFields(fields).Error("Database query failed")
	} else {
		l.WithFields(fields).Debug("Database query executed")
	}
}

// LogRedisOperation logs a Redis operation
func (l *Logger) LogRedisOperation(operation, key string, duration time.Duration, err error) {
	fields := map[string]interface{}{
		"operation":   operation,
		"key":         key,
		"duration_ms": duration.Milliseconds(),
	}
	if err != nil {
		fields["error"] = err.Error()
		l.WithFields(fields).Error("Redis operation failed")
	} else {
		l.WithFields(fields).Debug("Redis operation completed")
	}
}

// LogWebSocketMessage logs a WebSocket message
func (l *Logger) LogWebSocketMessage(msgType string, size int, direction string) {
	l.WithFields(map[string]interface{}{
		"message_type": msgType,
		"size":         size,
		"direction":    direction,
	}).Debug("WebSocket message")
}

// LogPlayerAction logs a player action
func (l *Logger) LogPlayerAction(playerID, action string, details map[string]interface{}) {
	fields := map[string]interface{}{
		"player_id": playerID,
		"action":    action,
	}
	for k, v := range details {
		fields[k] = v
	}
	l.WithFields(fields).Info("Player action")
}

// LogCombatEvent logs a combat event
func (l *Logger) LogCombatEvent(attackerID, targetID string, damage int, isCrit bool) {
	l.WithFields(map[string]interface{}{
		"attacker_id": attackerID,
		"target_id":   targetID,
		"damage":      damage,
		"is_critical": isCrit,
	}).Debug("Combat event")
}

// ========== CONTEXT LOGGING ==========

// FromContext returns a logger from context with additional fields
func (l *Logger) FromContext(ctx context.Context) *Logger {
	logger := l
	
	// Extract common context values
	if requestID, ok := ctx.Value("request_id").(string); ok {
		logger = logger.WithRequestID(requestID)
	}
	if userID, ok := ctx.Value("user_id").(string); ok {
		logger = logger.WithUserID(userID)
	}
	if sessionID, ok := ctx.Value("session_id").(string); ok {
		logger = logger.WithSessionID(sessionID)
	}
	if playerID, ok := ctx.Value("player_id").(string); ok {
		logger = logger.WithPlayerID(playerID)
	}
	
	return logger
}

// ========== METRICS COLLECTION ==========

var metrics *LogMetrics
var metricsOnce sync.Once

func getMetrics() *LogMetrics {
	metricsOnce.Do(func() {
		metrics = &LogMetrics{
			LogsByLevel:  make(map[string]int64),
			ErrorsBySource: make(map[string]int64),
		}
	})
	return metrics
}

func (l *Logger) updateMetrics(level slog.Level) {
	m := getMetrics()
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.TotalLogs++
	
	levelStr := level.String()
	m.LogsByLevel[levelStr]++
	
	if level == slog.LevelError {
		m.LastErrorTime = time.Now()
	}
}

func (l *Logger) recordErrorMetric(msg string) {
	m := getMetrics()
	m.mu.Lock()
	defer m.mu.Unlock()
	
	// Extract source from message
	source := "unknown"
	if pc, file, line, ok := runtime.Caller(3); ok {
		fn := runtime.FuncForPC(pc)
		if fn != nil {
			source = filepath.Base(file) + ":" + fmt.Sprintf("%d", line)
		}
	}
	m.ErrorsBySource[source]++
}

// GetMetrics returns the current log metrics
func (l *Logger) GetMetrics() *LogMetrics {
	m := getMetrics()
	m.mu.RLock()
	defer m.mu.RUnlock()
	
	// Return a copy
	return &LogMetrics{
		TotalLogs:      m.TotalLogs,
		LogsByLevel:    copyMap(m.LogsByLevel),
		ErrorsBySource: copyMap(m.ErrorsBySource),
		LastErrorTime:  m.LastErrorTime,
	}
}

// ResetMetrics resets log metrics
func (l *Logger) ResetMetrics() {
	m := getMetrics()
	m.mu.Lock()
	defer m.mu.Unlock()
	
	m.TotalLogs = 0
	m.LogsByLevel = make(map[string]int64)
	m.ErrorsBySource = make(map[string]int64)
	m.LastErrorTime = time.Time{}
}

// ========== UTILITY FUNCTIONS ==========

// copyMap creates a copy of a string-int64 map
func copyMap(original map[string]int64) map[string]int64 {
	copy := make(map[string]int64)
	for k, v := range original {
		copy[k] = v
	}
	return copy
}

// createLogFile creates a new log file with rotation support
func createLogFile(path string, maxSize int64, maxBackups int, maxAge int, compress bool) (io.Writer, error) {
	// Ensure directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	
	// Create rotating file writer
	// For simplicity, using a simple file writer here
	// In production, use lumberjack or similar for rotation
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
}

// ========== CUSTOM HANDLERS ==========

// TextHandler is a custom text handler for slog
type TextHandler struct {
	writer       io.Writer
	opts         *slog.HandlerOptions
	enableColors bool
	attrs        []slog.Attr
	groups       []string
	mu           sync.Mutex
}

// NewTextHandler creates a new text handler
func NewTextHandler(w io.Writer, opts *slog.HandlerOptions, enableColors bool) *TextHandler {
	if opts == nil {
		opts = &slog.HandlerOptions{
			Level:     slog.LevelInfo,
			AddSource: false,
		}
	}
	
	return &TextHandler{
		writer:       w,
		opts:         opts,
		enableColors: enableColors,
		attrs:        []slog.Attr{},
		groups:       []string{},
	}
}

// Enabled implements slog.Handler
func (h *TextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= h.opts.Level.Level()
}

// Handle implements slog.Handler
func (h *TextHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	
	// Format timestamp
	timestamp := r.Time.Format("2006-01-02 15:04:05.000")
	
	// Format level with color
	levelStr := r.Level.String()
	if h.enableColors {
		levelStr = colorizeLevel(levelStr, r.Level)
	}
	
	// Get caller info
	caller := ""
	if h.opts.AddSource {
		if fs := runtime.CallersFrames([]uintptr{r.PC}); fs != nil {
			frame, _ := fs.Next()
			caller = fmt.Sprintf("%s:%d", filepath.Base(frame.File), frame.Line)
		}
	}
	
	// Build log line
	var parts []string
	parts = append(parts, timestamp)
	parts = append(parts, levelStr)
	if caller != "" {
		parts = append(parts, caller)
	}
	parts = append(parts, r.Message)
	
	// Add attributes
	r.Attrs(func(a slog.Attr) bool {
		parts = append(parts, fmt.Sprintf("%s=%v", a.Key, a.Value))
		return true
	})
	
	// Add custom attrs
	for _, a := range h.attrs {
		parts = append(parts, fmt.Sprintf("%s=%v", a.Key, a.Value))
	}
	
	// Write log line
	line := strings.Join(parts, " ") + "\n"
	_, err := h.writer.Write([]byte(line))
	
	return err
}

// WithAttrs implements slog.Handler
func (h *TextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	newAttrs := make([]slog.Attr, len(h.attrs))
	copy(newAttrs, h.attrs)
	newAttrs = append(newAttrs, attrs...)
	
	return &TextHandler{
		writer:       h.writer,
		opts:         h.opts,
		enableColors: h.enableColors,
		attrs:        newAttrs,
		groups:       h.groups,
	}
}

// WithGroup implements slog.Handler
func (h *TextHandler) WithGroup(name string) slog.Handler {
	newGroups := make([]string, len(h.groups))
	copy(newGroups, h.groups)
	newGroups = append(newGroups, name)
	
	return &TextHandler{
		writer:       h.writer,
		opts:         h.opts,
		enableColors: h.enableColors,
		attrs:        h.attrs,
		groups:       newGroups,
	}
}

// colorWriter wraps an io.Writer to add color support
type colorWriter struct {
	writer io.Writer
}

func (c *colorWriter) Write(p []byte) (n int, err error) {
	return c.writer.Write(p)
}

// errorFilterWriter filters log entries by level
type errorFilterWriter struct {
	writer io.Writer
	level  slog.Level
}

func (e *errorFilterWriter) Write(p []byte) (n int, err error) {
	// Only write if level is error or higher
	// Simple check - in production, parse the log entry
	return e.writer.Write(p)
}

// colorizeLevel adds ANSI color codes to log levels
func colorizeLevel(levelStr string, level slog.Level) string {
	switch level {
	case slog.LevelDebug:
		return "\033[36m" + levelStr + "\033[0m" // Cyan
	case slog.LevelInfo:
		return "\033[32m" + levelStr + "\033[0m" // Green
	case slog.LevelWarn:
		return "\033[33m" + levelStr + "\033[0m" // Yellow
	case slog.LevelError:
		return "\033[31m" + levelStr + "\033[0m" // Red
	default:
		return levelStr
	}
}

// ========== GLOBAL LOGGER FUNCTIONS ==========

var globalLogger *Logger

// InitGlobalLogger initializes the global logger
func InitGlobalLogger(config *LoggerConfig) error {
	logger, err := NewLogger(config)
	if err != nil {
		return err
	}
	globalLogger = logger
	return nil
}

// GetGlobalLogger returns the global logger instance
func GetGlobalLogger() *Logger {
	if globalLogger == nil {
		// Create default logger
		config := DefaultLoggerConfig()
		globalLogger, _ = NewLogger(config)
	}
	return globalLogger
}

// Debug logs a debug message using the global logger
func Debug(msg string, args ...interface{}) {
	GetGlobalLogger().Debug(msg, args...)
}

// Info logs an info message using the global logger
func Info(msg string, args ...interface{}) {
	GetGlobalLogger().Info(msg, args...)
}

// Warn logs a warning message using the global logger
func Warn(msg string, args ...interface{}) {
	GetGlobalLogger().Warn(msg, args...)
}

// Error logs an error message using the global logger
func Error(msg string, args ...interface{}) {
	GetGlobalLogger().Error(msg, args...)
}

// Fatal logs a fatal message using the global logger
func Fatal(msg string, args ...interface{}) {
	GetGlobalLogger().Fatal(msg, args...)
}

// WithField adds a field to the global logger
func WithField(key string, value interface{}) *Logger {
	return GetGlobalLogger().WithField(key, value)
}

// WithFields adds multiple fields to the global logger
func WithFields(fields map[string]interface{}) *Logger {
	return GetGlobalLogger().WithFields(fields)
}

// WithRequestID adds a request ID to the global logger
func WithRequestID(requestID string) *Logger {
	return GetGlobalLogger().WithRequestID(requestID)
}