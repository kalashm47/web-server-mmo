// internal/services/chat/queue.go
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// MessageQueue manages message queuing for the chat system
type MessageQueue struct {
	redisClient *redis.Client
	queues      map[string]*Queue
	mu          sync.RWMutex
	config      *QueueConfig
	workers     map[string]*WorkerPool
}

// Queue represents a single message queue
type Queue struct {
	Name       string        `json:"name"`
	Type       string        `json:"type"` // channel, user, system
	Size       int64         `json:"size"`
	CreatedAt  time.Time     `json:"created_at"`
	TTL        time.Duration `json:"ttl"`
	MaxSize    int64         `json:"max_size"`
	Processors int           `json:"processors"`
}

// QueueConfig holds configuration for the message queue system
type QueueConfig struct {
	DefaultTTL          time.Duration
	MaxQueueSize        int64
	BatchSize           int
	WorkerCount         int
	ProcessingTimeout   time.Duration
	RetryCount          int
	RetryDelay          time.Duration
	EnableDeadLetter    bool
	DeadLetterTTL       time.Duration
	EnableMetrics       bool
}

// QueueMessage represents a message in the queue
type QueueMessage struct {
	ID           string                 `json:"id"`
	QueueName    string                 `json:"queue_name"`
	Channel      string                 `json:"channel"`
	UserID       string                 `json:"user_id"`
	Username     string                 `json:"username"`
	Message      interface{}            `json:"message"`
	Priority     int                    `json:"priority"`      // 0=low, 1=normal, 2=high
	Attempts     int                    `json:"attempts"`       // Number of processing attempts
	CreatedAt    time.Time              `json:"created_at"`
	ScheduledFor time.Time              `json:"scheduled_for"`  // For delayed messages
	ExpiresAt    time.Time              `json:"expires_at"`
	Metadata     map[string]interface{} `json:"metadata"`
}

// MessageProcessor is a function that processes a queue message
type MessageProcessor func(ctx context.Context, msg *QueueMessage) error

// WorkerPool manages worker goroutines for processing queues
type WorkerPool struct {
	name       string
	workers    int
	processor  MessageProcessor
	queue      chan *QueueMessage
	wg         sync.WaitGroup
	stopChan   chan struct{}
	metrics    *WorkerMetrics
}

// WorkerMetrics tracks worker performance metrics
type WorkerMetrics struct {
	ProcessedCount   int64
	ErrorCount       int64
	RetryCount       int64
	DeadLetterCount  int64
	AvgProcessTime   time.Duration
	mu               sync.RWMutex
}

// DefaultQueueConfig returns default queue configuration
func DefaultQueueConfig() *QueueConfig {
	return &QueueConfig{
		DefaultTTL:        1 * time.Hour,
		MaxQueueSize:      10000,
		BatchSize:         10,
		WorkerCount:       5,
		ProcessingTimeout: 30 * time.Second,
		RetryCount:        3,
		RetryDelay:        5 * time.Second,
		EnableDeadLetter:  true,
		DeadLetterTTL:     24 * time.Hour,
		EnableMetrics:     true,
	}
}

// NewMessageQueue creates a new message queue system
func NewMessageQueue(redisClient *redis.Client, config *QueueConfig) *MessageQueue {
	if config == nil {
		config = DefaultQueueConfig()
	}
	
	mq := &MessageQueue{
		redisClient: redisClient,
		queues:      make(map[string]*Queue),
		config:      config,
		workers:     make(map[string]*WorkerPool),
	}
	
	return mq
}

// CreateQueue creates a new queue
func (mq *MessageQueue) CreateQueue(ctx context.Context, name, queueType string, ttl time.Duration, maxSize int64) error {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	
	if _, exists := mq.queues[name]; exists {
		return fmt.Errorf("queue %s already exists", name)
	}
	
	if ttl == 0 {
		ttl = mq.config.DefaultTTL
	}
	
	if maxSize == 0 {
		maxSize = mq.config.MaxQueueSize
	}
	
	queue := &Queue{
		Name:       name,
		Type:       queueType,
		Size:       0,
		CreatedAt:  time.Now(),
		TTL:        ttl,
		MaxSize:    maxSize,
		Processors: 0,
	}
	
	mq.queues[name] = queue
	
	// Store queue info in Redis
	queueKey := fmt.Sprintf("queue:info:%s", name)
	queueJSON, _ := json.Marshal(queue)
	err := mq.redisClient.Set(ctx, queueKey, queueJSON, ttl).Err()
	
	return err
}

// DeleteQueue removes a queue and all its messages
func (mq *MessageQueue) DeleteQueue(ctx context.Context, name string) error {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	
	if _, exists := mq.queues[name]; !exists {
		return fmt.Errorf("queue %s does not exist", name)
	}
	
	// Stop workers for this queue
	if worker, exists := mq.workers[name]; exists {
		worker.Stop()
		delete(mq.workers, name)
	}
	
	// Delete queue from Redis
	queueKey := fmt.Sprintf("queue:info:%s", name)
	mq.redisClient.Del(ctx, queueKey)
	
	// Delete all messages in queue
	messagesKey := fmt.Sprintf("queue:messages:%s", name)
	mq.redisClient.Del(ctx, messagesKey)
	
	delete(mq.queues, name)
	
	return nil
}

// Enqueue adds a message to a queue
func (mq *MessageQueue) Enqueue(ctx context.Context, queueName string, message interface{}, priority int, delay time.Duration) error {
	mq.mu.RLock()
	queue, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return fmt.Errorf("queue %s does not exist", queueName)
	}
	
	// Check queue size limit
	if queue.Size >= queue.MaxSize {
		return fmt.Errorf("queue %s is full (max size: %d)", queueName, queue.MaxSize)
	}
	
	// Create queue message
	now := time.Now()
	queueMsg := &QueueMessage{
		ID:           generateQueueMessageID(),
		QueueName:    queueName,
		Message:      message,
		Priority:     priority,
		Attempts:     0,
		CreatedAt:    now,
		ScheduledFor: now.Add(delay),
		ExpiresAt:    now.Add(queue.TTL),
		Metadata:     make(map[string]interface{}),
	}
	
	// Store message in Redis
	msgJSON, err := json.Marshal(queueMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}
	
	// Use sorted set for priority queue
	score := float64(queueMsg.ScheduledFor.Unix())
	if priority == 2 { // High priority
		score = float64(now.Unix()) - 1000000
	} else if priority == 0 { // Low priority
		score = float64(now.Unix()) + 1000000
	}
	
	messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
	err = mq.redisClient.ZAdd(ctx, messagesKey, redis.Z{
		Score:  score,
		Member: msgJSON,
	}).Err()
	
	if err != nil {
		return err
	}
	
	// Update queue size
	queue.Size++
	mq.updateQueueSize(ctx, queueName, queue.Size)
	
	// Set expiration for the queue
	mq.redisClient.Expire(ctx, messagesKey, queue.TTL)
	
	return nil
}

// Dequeue retrieves a message from a queue
func (mq *MessageQueue) Dequeue(ctx context.Context, queueName string) (*QueueMessage, error) {
	mq.mu.RLock()
	queue, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return nil, fmt.Errorf("queue %s does not exist", queueName)
	}
	
	messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
	
	// Get the next available message (oldest by score)
	result, err := mq.redisClient.ZRangeByScore(ctx, messagesKey, &redis.ZRangeBy{
		Min:    "-inf",
		Max:    fmt.Sprintf("%d", time.Now().Unix()),
		Offset: 0,
		Count:  1,
	}).Result()
	
	if err != nil {
		return nil, err
	}
	
	if len(result) == 0 {
		return nil, nil // No messages available
	}
	
	// Remove message from queue
	err = mq.redisClient.ZRem(ctx, messagesKey, result[0]).Err()
	if err != nil {
		return nil, err
	}
	
	// Parse message
	var queueMsg QueueMessage
	if err := json.Unmarshal([]byte(result[0]), &queueMsg); err != nil {
		return nil, err
	}
	
	// Update queue size
	queue.Size--
	mq.updateQueueSize(ctx, queueName, queue.Size)
	
	return &queueMsg, nil
}

// DequeueBatch retrieves multiple messages from a queue
func (mq *MessageQueue) DequeueBatch(ctx context.Context, queueName string, batchSize int) ([]*QueueMessage, error) {
	if batchSize <= 0 {
		batchSize = mq.config.BatchSize
	}
	
	messages := make([]*QueueMessage, 0, batchSize)
	
	for i := 0; i < batchSize; i++ {
		msg, err := mq.Dequeue(ctx, queueName)
		if err != nil {
			return messages, err
		}
		if msg == nil {
			break
		}
		messages = append(messages, msg)
	}
	
	return messages, nil
}

// Peek looks at the next message without removing it
func (mq *MessageQueue) Peek(ctx context.Context, queueName string) (*QueueMessage, error) {
	mq.mu.RLock()
	_, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return nil, fmt.Errorf("queue %s does not exist", queueName)
	}
	
	messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
	
	result, err := mq.redisClient.ZRangeByScore(ctx, messagesKey, &redis.ZRangeBy{
		Min:    "-inf",
		Max:    fmt.Sprintf("%d", time.Now().Unix()),
		Offset: 0,
		Count:  1,
	}).Result()
	
	if err != nil {
		return nil, err
	}
	
	if len(result) == 0 {
		return nil, nil
	}
	
	var queueMsg QueueMessage
	if err := json.Unmarshal([]byte(result[0]), &queueMsg); err != nil {
		return nil, err
	}
	
	return &queueMsg, nil
}

// GetQueueSize returns the current size of a queue
func (mq *MessageQueue) GetQueueSize(ctx context.Context, queueName string) (int64, error) {
	mq.mu.RLock()
	queue, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return 0, fmt.Errorf("queue %s does not exist", queueName)
	}
	
	messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
	size, err := mq.redisClient.ZCard(ctx, messagesKey).Result()
	if err != nil {
		return 0, err
	}
	
	return size, nil
}

// ProcessMessage processes a message with retry logic
func (mq *MessageQueue) ProcessMessage(ctx context.Context, msg *QueueMessage, processor MessageProcessor) error {
	msg.Attempts++
	
	// Create timeout context
	ctx, cancel := context.WithTimeout(ctx, mq.config.ProcessingTimeout)
	defer cancel()
	
	// Process message
	err := processor(ctx, msg)
	if err == nil {
		// Message processed successfully
		return nil
	}
	
	// Message failed - handle retry
	if msg.Attempts < mq.config.RetryCount {
		// Re-queue with delay
		delay := time.Duration(msg.Attempts) * mq.config.RetryDelay
		return mq.Enqueue(ctx, msg.QueueName, msg.Message, msg.Priority, delay)
	}
	
	// Max retries exceeded - move to dead letter queue
	if mq.config.EnableDeadLetter {
		return mq.moveToDeadLetter(ctx, msg, err)
	}
	
	return fmt.Errorf("message processing failed after %d attempts: %w", msg.Attempts, err)
}

// moveToDeadLetter moves a failed message to the dead letter queue
func (mq *MessageQueue) moveToDeadLetter(ctx context.Context, msg *QueueMessage, reason error) error {
	deadLetterKey := fmt.Sprintf("queue:deadletter:%s", msg.QueueName)
	
	deadMsg := struct {
		Message   *QueueMessage `json:"message"`
		Reason    string        `json:"reason"`
		Timestamp time.Time     `json:"timestamp"`
	}{
		Message:   msg,
		Reason:    reason.Error(),
		Timestamp: time.Now(),
	}
	
	msgJSON, err := json.Marshal(deadMsg)
	if err != nil {
		return err
	}
	
	err = mq.redisClient.LPush(ctx, deadLetterKey, msgJSON).Err()
	if err != nil {
		return err
	}
	
	mq.redisClient.Expire(ctx, deadLetterKey, mq.config.DeadLetterTTL)
	
	return nil
}

// StartWorker starts a worker for a specific queue
func (mq *MessageQueue) StartWorker(ctx context.Context, queueName string, processor MessageProcessor) error {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	
	if _, exists := mq.queues[queueName]; !exists {
		return fmt.Errorf("queue %s does not exist", queueName)
	}
	
	if _, exists := mq.workers[queueName]; exists {
		return fmt.Errorf("worker already running for queue %s", queueName)
	}
	
	workerPool := &WorkerPool{
		name:      queueName,
		workers:   mq.config.WorkerCount,
		processor: processor,
		queue:     make(chan *QueueMessage, 100),
		stopChan:  make(chan struct{}),
		metrics:   &WorkerMetrics{},
	}
	
	mq.workers[queueName] = workerPool
	
	// Start worker goroutines
	for i := 0; i < workerPool.workers; i++ {
		workerPool.wg.Add(1)
		go mq.workerLoop(ctx, workerPool, i)
	}
	
	// Start message fetcher
	go mq.messageFetcher(ctx, queueName, workerPool)
	
	return nil
}

// workerLoop processes messages from the worker queue
func (mq *MessageQueue) workerLoop(ctx context.Context, pool *WorkerPool, workerID int) {
	defer pool.wg.Done()
	
	for {
		select {
		case <-pool.stopChan:
			return
		case <-ctx.Done():
			return
		case msg, ok := <-pool.queue:
			if !ok {
				return
			}
			
			startTime := time.Now()
			
			// Process message
			err := mq.ProcessMessage(ctx, msg, pool.processor)
			
			// Update metrics
			if mq.config.EnableMetrics {
				pool.metrics.mu.Lock()
				pool.metrics.ProcessedCount++
				if err != nil {
					pool.metrics.ErrorCount++
					if msg.Attempts >= mq.config.RetryCount {
						pool.metrics.DeadLetterCount++
					} else {
						pool.metrics.RetryCount++
					}
				}
				pool.metrics.AvgProcessTime = (pool.metrics.AvgProcessTime + time.Since(startTime)) / 2
				pool.metrics.mu.Unlock()
			}
		}
	}
}

// messageFetcher continuously fetches messages from Redis and feeds them to workers
func (mq *MessageQueue) messageFetcher(ctx context.Context, queueName string, pool *WorkerPool) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	
	for {
		select {
		case <-pool.stopChan:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Fetch batch of messages
			messages, err := mq.DequeueBatch(ctx, queueName, mq.config.BatchSize)
			if err != nil {
				continue
			}
			
			// Feed messages to workers
			for _, msg := range messages {
				select {
				case pool.queue <- msg:
				default:
					// Queue is full, put message back
					mq.Enqueue(ctx, queueName, msg.Message, msg.Priority, 0)
				}
			}
		}
	}
}

// StopWorker stops the worker for a specific queue
func (mq *MessageQueue) StopWorker(ctx context.Context, queueName string) error {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	
	worker, exists := mq.workers[queueName]
	if !exists {
		return fmt.Errorf("no worker running for queue %s", queueName)
	}
	
	close(worker.stopChan)
	worker.wg.Wait()
	
	delete(mq.workers, queueName)
	
	return nil
}

// GetWorkerMetrics returns metrics for a worker
func (mq *MessageQueue) GetWorkerMetrics(queueName string) (*WorkerMetrics, error) {
	mq.mu.RLock()
	defer mq.mu.RUnlock()
	
	worker, exists := mq.workers[queueName]
	if !exists {
		return nil, fmt.Errorf("no worker for queue %s", queueName)
	}
	
	return worker.metrics, nil
}

// CleanupExpiredMessages removes expired messages from queues
func (mq *MessageQueue) CleanupExpiredMessages(ctx context.Context) error {
	mq.mu.RLock()
	queues := make([]string, 0, len(mq.queues))
	for name := range mq.queues {
		queues = append(queues, name)
	}
	mq.mu.RUnlock()
	
	for _, queueName := range queues {
		messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
		
		// Remove messages that have expired
		err := mq.redisClient.ZRemRangeByScore(ctx, messagesKey, "-inf", fmt.Sprintf("%d", time.Now().Unix())).Err()
		if err != nil {
			continue
		}
		
		// Update queue size
		size, _ := mq.redisClient.ZCard(ctx, messagesKey).Result()
		mq.updateQueueSize(ctx, queueName, size)
	}
	
	return nil
}

// GetQueueStats returns statistics for a queue
func (mq *MessageQueue) GetQueueStats(ctx context.Context, queueName string) (map[string]interface{}, error) {
	mq.mu.RLock()
	queue, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return nil, fmt.Errorf("queue %s does not exist", queueName)
	}
	
	size, err := mq.GetQueueSize(ctx, queueName)
	if err != nil {
		return nil, err
	}
	
	stats := map[string]interface{}{
		"name":        queue.Name,
		"type":        queue.Type,
		"size":        size,
		"max_size":    queue.MaxSize,
		"created_at":  queue.CreatedAt,
		"ttl":         queue.TTL,
		"processors":  queue.Processors,
	}
	
	// Add worker metrics if available
	if worker, exists := mq.workers[queueName]; exists && mq.config.EnableMetrics {
		worker.metrics.mu.RLock()
		stats["metrics"] = map[string]interface{}{
			"processed_count":  worker.metrics.ProcessedCount,
			"error_count":      worker.metrics.ErrorCount,
			"retry_count":      worker.metrics.RetryCount,
			"dead_letter_count": worker.metrics.DeadLetterCount,
			"avg_process_time": worker.metrics.AvgProcessTime,
		}
		worker.metrics.mu.RUnlock()
	}
	
	return stats, nil
}

// GetAllQueueStats returns statistics for all queues
func (mq *MessageQueue) GetAllQueueStats(ctx context.Context) (map[string]interface{}, error) {
	mq.mu.RLock()
	defer mq.mu.RUnlock()
	
	stats := make(map[string]interface{})
	
	for name := range mq.queues {
		queueStats, err := mq.GetQueueStats(ctx, name)
		if err == nil {
			stats[name] = queueStats
		}
	}
	
	return stats, nil
}

// ClearQueue removes all messages from a queue
func (mq *MessageQueue) ClearQueue(ctx context.Context, queueName string) error {
	mq.mu.RLock()
	_, exists := mq.queues[queueName]
	mq.mu.RUnlock()
	
	if !exists {
		return fmt.Errorf("queue %s does not exist", queueName)
	}
	
	messagesKey := fmt.Sprintf("queue:messages:%s", queueName)
	err := mq.redisClient.Del(ctx, messagesKey).Err()
	if err != nil {
		return err
	}
	
	mq.updateQueueSize(ctx, queueName, 0)
	
	return nil
}

// updateQueueSize updates the size of a queue in memory
func (mq *MessageQueue) updateQueueSize(ctx context.Context, queueName string, size int64) {
	mq.mu.Lock()
	defer mq.mu.Unlock()
	
	if queue, exists := mq.queues[queueName]; exists {
		queue.Size = size
	}
}

// StartCleanupScheduler starts a background goroutine to clean up expired messages
func (mq *MessageQueue) StartCleanupScheduler(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			mq.CleanupExpiredMessages(ctx)
		}
	}
}

// generateQueueMessageID generates a unique ID for a queue message
func generateQueueMessageID() string {
	return fmt.Sprintf("qmsg_%d", time.Now().UnixNano())
}

// ========== CHAT-SPECIFIC QUEUE FUNCTIONS ==========

// EnqueueChatMessage adds a chat message to the appropriate queue
func (mq *MessageQueue) EnqueueChatMessage(ctx context.Context, channelName string, chatMsg *ChatMessage, priority int) error {
	queueName := fmt.Sprintf("chat:%s", channelName)
	
	// Ensure queue exists
	err := mq.CreateQueue(ctx, queueName, "chat", 1*time.Hour, 5000)
	if err != nil && err.Error() != "queue chat:"+channelName+" already exists" {
		return err
	}
	
	return mq.Enqueue(ctx, queueName, chatMsg, priority, 0)
}

// ProcessChatQueue processes messages from a chat queue
func (mq *MessageQueue) ProcessChatQueue(ctx context.Context, channelName string, processor MessageProcessor) error {
	queueName := fmt.Sprintf("chat:%s", channelName)
	return mq.StartWorker(ctx, queueName, processor)
}

// GetPendingChatMessages returns the number of pending chat messages for a channel
func (mq *MessageQueue) GetPendingChatMessages(ctx context.Context, channelName string) (int64, error) {
	queueName := fmt.Sprintf("chat:%s", channelName)
	return mq.GetQueueSize(ctx, queueName)
}

// ========== BROADCAST QUEUE FUNCTIONS ==========

// BroadcastToQueue broadcasts a message to multiple queues
func (mq *MessageQueue) BroadcastToQueue(ctx context.Context, queueNames []string, message interface{}, priority int) error {
	var errors []error
	
	for _, queueName := range queueNames {
		err := mq.Enqueue(ctx, queueName, message, priority, 0)
		if err != nil {
			errors = append(errors, err)
		}
	}
	
	if len(errors) > 0 {
		return fmt.Errorf("broadcast completed with %d errors: %v", len(errors), errors)
	}
	
	return nil
}

// FanOutQueue distributes a message to multiple queues based on a routing key
func (mq *MessageQueue) FanOutQueue(ctx context.Context, routingKey string, message interface{}, priority int) error {
	// Find all queues matching the routing key pattern
	mq.mu.RLock()
	var matchingQueues []string
	for name := range mq.queues {
		if name == routingKey || containsWildcardMatch(name, routingKey) {
			matchingQueues = append(matchingQueues, name)
		}
	}
	mq.mu.RUnlock()
	
	if len(matchingQueues) == 0 {
		return fmt.Errorf("no queues match routing key: %s", routingKey)
	}
	
	return mq.BroadcastToQueue(ctx, matchingQueues, message, priority)
}

// containsWildcardMatch checks if a queue name matches a wildcard pattern
func containsWildcardMatch(queueName, pattern string) bool {
	// Simple wildcard matching (* for any characters)
	if pattern == "*" {
		return true
	}
	
	// Check if pattern ends with *
	if len(pattern) > 1 && pattern[len(pattern)-1] == '*' {
		prefix := pattern[:len(pattern)-1]
		return len(queueName) >= len(prefix) && queueName[:len(prefix)] == prefix
	}
	
	return false
}