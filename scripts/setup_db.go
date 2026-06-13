// scripts/backup_world.go
package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/redis/go-redis/v9"
)

// BackupConfig holds configuration for the world backup
type BackupConfig struct {
	// Redis configuration
	RedisHost     string
	RedisPort     int
	RedisPassword string
	RedisDB       int

	// Backup configuration
	BackupDir      string
	BackupPrefix   string
	CompressBackup bool
	RetentionDays  int

	// What to backup
	BackupZones    bool
	BackupPlayers  bool
	BackupNPCs     bool
	BackupObjects  bool
	BackupGuilds   bool
	BackupParties  bool
	BackupChat     bool
	BackupEconomy  bool
}

// WorldBackup represents a complete world backup
type WorldBackup struct {
	ID          string                 `json:"id"`
	Timestamp   time.Time              `json:"timestamp"`
	Version     string                 `json:"version"`
	Zones       map[string]interface{} `json:"zones,omitempty"`
	Players     map[string]interface{} `json:"players,omitempty"`
	NPCs        map[string]interface{} `json:"npcs,omitempty"`
	Objects     map[string]interface{} `json:"objects,omitempty"`
	Guilds      map[string]interface{} `json:"guilds,omitempty"`
	Parties     map[string]interface{} `json:"parties,omitempty"`
	ChatHistory map[string]interface{} `json:"chat_history,omitempty"`
	Economy     map[string]interface{} `json:"economy,omitempty"`
	Metadata    map[string]interface{} `json:"metadata"`
}

// BackupStats contains statistics about the backup operation
type BackupStats struct {
	StartTime       time.Time     `json:"start_time"`
	EndTime         time.Time     `json:"end_time"`
	Duration        time.Duration `json:"duration"`
	TotalKeys       int           `json:"total_keys"`
	TotalSizeBytes  int64         `json:"total_size_bytes"`
	BackupFileName  string        `json:"backup_file_name"`
	CompressedSize  int64         `json:"compressed_size_bytes,omitempty"`
	ZonesCount      int           `json:"zones_count"`
	PlayersCount    int           `json:"players_count"`
	NPCsCount       int           `json:"npcs_count"`
	ObjectsCount    int           `json:"objects_count"`
	GuildsCount     int           `json:"guilds_count"`
	PartiesCount    int           `json:"parties_count"`
	Errors          []string      `json:"errors,omitempty"`
}

func main() {
	// Parse command line flags
	config := parseFlags()

	fmt.Println("=== World Backup Tool ===")
	fmt.Printf("Backup directory: %s\n", config.BackupDir)
	fmt.Printf("Compression: %v\n", config.CompressBackup)
	fmt.Printf("Retention: %d days\n", config.RetentionDays)

	// Create backup directory if it doesn't exist
	if err := os.MkdirAll(config.BackupDir, 0755); err != nil {
		fmt.Printf("Error creating backup directory: %v\n", err)
		os.Exit(1)
	}

	// Connect to Redis
	redisClient := connectToRedis(config)
	defer redisClient.Close()

	// Test connection
	ctx := context.Background()
	if err := redisClient.Ping(ctx).Err(); err != nil {
		fmt.Printf("Error connecting to Redis: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Connected to Redis successfully")

	// Perform backup
	backup, stats, err := performBackup(ctx, redisClient, config)
	if err != nil {
		fmt.Printf("Error performing backup: %v\n", err)
		os.Exit(1)
	}

	// Save backup to file
	if err := saveBackupToFile(backup, stats, config); err != nil {
		fmt.Printf("Error saving backup: %v\n", err)
		os.Exit(1)
	}

	// Clean old backups
	if err := cleanOldBackups(config); err != nil {
		fmt.Printf("Warning: Failed to clean old backups: %v\n", err)
	}

	// Print statistics
	printStats(stats)

	fmt.Println("Backup completed successfully!")
}

// parseFlags parses command line flags
func parseFlags() *BackupConfig {
	config := &BackupConfig{}

	// Redis flags
	flag.StringVar(&config.RedisHost, "redis-host", "localhost", "Redis host")
	flag.IntVar(&config.RedisPort, "redis-port", 6379, "Redis port")
	flag.StringVar(&config.RedisPassword, "redis-password", "", "Redis password")
	flag.IntVar(&config.RedisDB, "redis-db", 0, "Redis database")

	// Backup flags
	flag.StringVar(&config.BackupDir, "backup-dir", "./backups", "Backup directory")
	flag.StringVar(&config.BackupPrefix, "backup-prefix", "world_backup", "Backup file prefix")
	flag.BoolVar(&config.CompressBackup, "compress", true, "Compress backup with gzip")
	flag.IntVar(&config.RetentionDays, "retention", 7, "Number of days to keep backups")

	// What to backup flags
	flag.BoolVar(&config.BackupZones, "backup-zones", true, "Backup zones")
	flag.BoolVar(&config.BackupPlayers, "backup-players", true, "Backup players")
	flag.BoolVar(&config.BackupNPCs, "backup-npcs", true, "Backup NPCs")
	flag.BoolVar(&config.BackupObjects, "backup-objects", true, "Backup objects")
	flag.BoolVar(&config.BackupGuilds, "backup-guilds", true, "Backup guilds")
	flag.BoolVar(&config.BackupParties, "backup-parties", true, "Backup parties")
	flag.BoolVar(&config.BackupChat, "backup-chat", true, "Backup chat history")
	flag.BoolVar(&config.BackupEconomy, "backup-economy", true, "Backup economy data")

	flag.Parse()

	return config
}

// connectToRedis establishes connection to Redis
func connectToRedis(config *BackupConfig) *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%d", config.RedisHost, config.RedisPort),
		Password: config.RedisPassword,
		DB:       config.RedisDB,
	})
}

// performBackup performs the actual backup operation
func performBackup(ctx context.Context, redisClient *redis.Client, config *BackupConfig) (*WorldBackup, *BackupStats, error) {
	stats := &BackupStats{
		StartTime: time.Now(),
		Errors:    make([]string, 0),
	}

	backup := &WorldBackup{
		ID:        generateBackupID(),
		Timestamp: time.Now(),
		Version:   "1.0",
		Metadata:  make(map[string]interface{}),
	}

	// Add metadata
	backup.Metadata["redis_host"] = config.RedisHost
	backup.Metadata["redis_db"] = config.RedisDB
	backup.Metadata["backup_tool_version"] = "1.0"

	// Backup zones
	if config.BackupZones {
		fmt.Println("Backing up zones...")
		zones, count, err := backupZones(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup zones: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Zones = zones
			stats.ZonesCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d zones\n", count)
		}
	}

	// Backup players
	if config.BackupPlayers {
		fmt.Println("Backing up players...")
		players, count, err := backupPlayers(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup players: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Players = players
			stats.PlayersCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d players\n", count)
		}
	}

	// Backup NPCs
	if config.BackupNPCs {
		fmt.Println("Backing up NPCs...")
		npcs, count, err := backupNPCs(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup NPCs: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.NPCs = npcs
			stats.NPCsCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d NPCs\n", count)
		}
	}

	// Backup objects
	if config.BackupObjects {
		fmt.Println("Backing up objects...")
		objects, count, err := backupObjects(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup objects: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Objects = objects
			stats.ObjectsCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d objects\n", count)
		}
	}

	// Backup guilds
	if config.BackupGuilds {
		fmt.Println("Backing up guilds...")
		guilds, count, err := backupGuilds(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup guilds: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Guilds = guilds
			stats.GuildsCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d guilds\n", count)
		}
	}

	// Backup parties
	if config.BackupParties {
		fmt.Println("Backing up parties...")
		parties, count, err := backupParties(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup parties: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Parties = parties
			stats.PartiesCount = count
			stats.TotalKeys += count
			fmt.Printf("  Backed up %d parties\n", count)
		}
	}

	// Backup chat history
	if config.BackupChat {
		fmt.Println("Backing up chat history...")
		chatHistory, count, err := backupChatHistory(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup chat history: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.ChatHistory = chatHistory
			stats.TotalKeys += count
			fmt.Printf("  Backed up chat history from %d channels\n", count)
		}
	}

	// Backup economy data
	if config.BackupEconomy {
		fmt.Println("Backing up economy data...")
		economy, err := backupEconomy(ctx, redisClient)
		if err != nil {
			stats.Errors = append(stats.Errors, fmt.Sprintf("Failed to backup economy: %v", err))
			fmt.Printf("Warning: %v\n", err)
		} else {
			backup.Economy = economy
			fmt.Println("  Backed up economy data")
		}
	}

	stats.EndTime = time.Now()
	stats.Duration = stats.EndTime.Sub(stats.StartTime)

	return backup, stats, nil
}

// backupZones backs up all zones from Redis
func backupZones(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "zone:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	zones := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		data, err := redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var zone interface{}
		if err := json.Unmarshal([]byte(data), &zone); err != nil {
			continue
		}

		zones[key] = zone
		count++
	}

	return zones, count, nil
}

// backupPlayers backs up all players from Redis
func backupPlayers(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	patterns := []string{"player:*", "user:*", "session:*"}
	players := make(map[string]interface{})
	count := 0

	for _, pattern := range patterns {
		keys, err := redisClient.Keys(ctx, pattern).Result()
		if err != nil {
			continue
		}

		for _, key := range keys {
			data, err := redisClient.Get(ctx, key).Result()
			if err != nil {
				continue
			}

			var player interface{}
			if err := json.Unmarshal([]byte(data), &player); err != nil {
				continue
			}

			players[key] = player
			count++
		}
	}

	return players, count, nil
}

// backupNPCs backs up all NPCs from Redis
func backupNPCs(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "world:npc:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	npcs := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		data, err := redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var npc interface{}
		if err := json.Unmarshal([]byte(data), &npc); err != nil {
			continue
		}

		npcs[key] = npc
		count++
	}

	return npcs, count, nil
}

// backupObjects backs up all world objects from Redis
func backupObjects(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "world:object:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	objects := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		data, err := redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var object interface{}
		if err := json.Unmarshal([]byte(data), &object); err != nil {
			continue
		}

		objects[key] = object
		count++
	}

	return objects, count, nil
}

// backupGuilds backs up all guilds from Redis
func backupGuilds(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "guild:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	guilds := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		data, err := redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var guild interface{}
		if err := json.Unmarshal([]byte(data), &guild); err != nil {
			continue
		}

		guilds[key] = guild
		count++
	}

	return guilds, count, nil
}

// backupParties backs up all parties from Redis
func backupParties(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "party:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	parties := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		data, err := redisClient.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var party interface{}
		if err := json.Unmarshal([]byte(data), &party); err != nil {
			continue
		}

		parties[key] = party
		count++
	}

	return parties, count, nil
}

// backupChatHistory backs up chat history from Redis
func backupChatHistory(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, int, error) {
	pattern := "chat:*"
	keys, err := redisClient.Keys(ctx, pattern).Result()
	if err != nil {
		return nil, 0, err
	}

	chatHistory := make(map[string]interface{})
	count := 0

	for _, key := range keys {
		// For lists, get all elements
		data, err := redisClient.LRange(ctx, key, 0, -1).Result()
		if err == nil && len(data) > 0 {
			chatHistory[key] = data
			count++
			continue
		}

		// For strings, get the value
		dataStr, err := redisClient.Get(ctx, key).Result()
		if err == nil {
			chatHistory[key] = dataStr
			count++
		}
	}

	return chatHistory, count, nil
}

// backupEconomy backs up economy data from Redis
func backupEconomy(ctx context.Context, redisClient *redis.Client) (map[string]interface{}, error) {
	economy := make(map[string]interface{})

	// Backup gold distribution
	goldKeys, err := redisClient.Keys(ctx, "player:gold:*").Result()
	if err == nil {
		goldData := make(map[string]interface{})
		for _, key := range goldKeys {
			data, err := redisClient.Get(ctx, key).Result()
			if err == nil {
				goldData[key] = data
			}
		}
		economy["gold_distribution"] = goldData
	}

	// Backup shop inventory
	shopKeys, err := redisClient.Keys(ctx, "shop:*").Result()
	if err == nil {
		shopData := make(map[string]interface{})
		for _, key := range shopKeys {
			data, err := redisClient.Get(ctx, key).Result()
			if err == nil {
				shopData[key] = data
			}
		}
		economy["shop_inventory"] = shopData
	}

	// Backup auction house
	auctionKeys, err := redisClient.Keys(ctx, "auction:*").Result()
	if err == nil {
		auctionData := make(map[string]interface{})
		for _, key := range auctionKeys {
			data, err := redisClient.Get(ctx, key).Result()
			if err == nil {
				auctionData[key] = data
			}
		}
		economy["auction_house"] = auctionData
	}

	return economy, nil
}

// saveBackupToFile saves the backup to a file
func saveBackupToFile(backup *WorldBackup, stats *BackupStats, config *BackupConfig) error {
	// Generate filename
	timestamp := backup.Timestamp.Format("20060102_150405")
	filename := fmt.Sprintf("%s_%s.json", config.BackupPrefix, timestamp)
	filePath := filepath.Join(config.BackupDir, filename)
	stats.BackupFileName = filename

	// Marshal backup data
	backupData, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		return err
	}

	stats.TotalSizeBytes = int64(len(backupData))

	// Save to file (with optional compression)
	if config.CompressBackup {
		return saveCompressedBackup(filePath, backupData, stats)
	}

	return savePlainBackup(filePath, backupData, stats)
}

// savePlainBackup saves backup without compression
func savePlainBackup(filePath string, data []byte, stats *BackupStats) error {
	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return err
	}
	fmt.Printf("Backup saved to: %s (Size: %.2f MB)\n", filePath, float64(len(data))/1024/1024)
	return nil
}

// saveCompressedBackup saves backup with gzip compression
func saveCompressedBackup(filePath string, data []byte, stats *BackupStats) error {
	gzFilePath := filePath + ".gz"
	file, err := os.Create(gzFilePath)
	if err != nil {
		return err
	}
	defer file.Close()

	gzWriter := gzip.NewWriter(file)
	defer gzWriter.Close()

	_, err = gzWriter.Write(data)
	if err != nil {
		return err
	}

	// Get compressed size
	fileInfo, err := file.Stat()
	if err == nil {
		stats.CompressedSize = fileInfo.Size()
		compressionRatio := float64(stats.CompressedSize) / float64(stats.TotalSizeBytes) * 100
		fmt.Printf("Backup saved to: %s.gz (Size: %.2f MB, Compression: %.1f%%)\n",
			filePath, float64(stats.CompressedSize)/1024/1024, compressionRatio)
	}

	return nil
}

// cleanOldBackups removes old backup files
func cleanOldBackups(config *BackupConfig) error {
	cutoffTime := time.Now().AddDate(0, 0, -config.RetentionDays)

	files, err := filepath.Glob(filepath.Join(config.BackupDir, config.BackupPrefix+"_*.json*"))
	if err != nil {
		return err
	}

	deletedCount := 0
	for _, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			continue
		}

		if info.ModTime().Before(cutoffTime) {
			if err := os.Remove(file); err != nil {
				fmt.Printf("Warning: Failed to delete old backup %s: %v\n", file, err)
			} else {
				deletedCount++
			}
		}
	}

	if deletedCount > 0 {
		fmt.Printf("Cleaned up %d old backup(s) (older than %d days)\n", deletedCount, config.RetentionDays)
	}

	return nil
}

// printStats prints backup statistics
func printStats(stats *BackupStats) {
	fmt.Println("\n=== Backup Statistics ===")
	fmt.Printf("Start time: %s\n", stats.StartTime.Format("2006-01-02 15:04:05"))
	fmt.Printf("End time: %s\n", stats.EndTime.Format("2006-01-02 15:04:05"))
	fmt.Printf("Duration: %s\n", stats.Duration)
	fmt.Printf("Total keys backed up: %d\n", stats.TotalKeys)
	fmt.Printf("Backup file: %s\n", stats.BackupFileName)
	fmt.Printf("File size: %.2f MB\n", float64(stats.TotalSizeBytes)/1024/1024)

	if stats.CompressedSize > 0 {
		fmt.Printf("Compressed size: %.2f MB\n", float64(stats.CompressedSize)/1024/1024)
		compressionRatio := float64(stats.CompressedSize) / float64(stats.TotalSizeBytes) * 100
		fmt.Printf("Compression ratio: %.1f%%\n", compressionRatio)
	}

	fmt.Println("\n=== Data Counts ===")
	fmt.Printf("Zones: %d\n", stats.ZonesCount)
	fmt.Printf("Players: %d\n", stats.PlayersCount)
	fmt.Printf("NPCs: %d\n", stats.NPCsCount)
	fmt.Printf("Objects: %d\n", stats.ObjectsCount)
	fmt.Printf("Guilds: %d\n", stats.GuildsCount)
	fmt.Printf("Parties: %d\n", stats.PartiesCount)

	if len(stats.Errors) > 0 {
		fmt.Println("\n=== Errors ===")
		for _, err := range stats.Errors {
			fmt.Printf("  - %s\n", err)
		}
	}
}

// generateBackupID generates a unique backup ID
func generateBackupID() string {
	return fmt.Sprintf("backup_%d_%s", time.Now().UnixNano(), randomString(8))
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