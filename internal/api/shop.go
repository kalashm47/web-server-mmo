// internal/api/shop.go
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// ShopAPI handles all shop-related operations
type ShopAPI struct {
	redisClient *redis.Client
}

// Item represents an in-game item
type Item struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Price       int     `json:"price"`
	Currency    string  `json:"currency"` // gold, gems, tokens
	Category    string  `json:"category"` // weapon, armor, potion, cosmetic
	Rarity      string  `json:"rarity"`   // common, rare, epic, legendary
	Level       int     `json:"level"`
	Stats       ItemStats `json:"stats"`
	Stackable   bool    `json:"stackable"`
	MaxStack    int     `json:"max_stack"`
	RequiredLevel int   `json:"required_level"`
	SellPrice   int     `json:"sell_price"`
}

// ItemStats represents the stat bonuses an item provides
type ItemStats struct {
	Attack    int `json:"attack"`
	Defense   int `json:"defense"`
	HP        int `json:"hp"`
	Mana      int `json:"mana"`
	Crit      int `json:"crit"`
	Speed     int `json:"speed"`
}

// BuyRequest represents a purchase request from a player
type BuyRequest struct {
	PlayerID   string `json:"player_id"`
	ItemID     string `json:"item_id"`
	Quantity   int    `json:"quantity"`
	Currency   string `json:"currency"`
}

// SellRequest represents a sell request from a player
type SellRequest struct {
	PlayerID   string `json:"player_id"`
	ItemID     string `json:"item_id"`
	Quantity   int    `json:"quantity"`
}

// InventoryItem represents an item in a player's inventory
type InventoryItem struct {
	ItemID     string `json:"item_id"`
	Quantity   int    `json:"quantity"`
	Equipped   bool   `json:"equipped"`
	AcquiredAt int64  `json:"acquired_at"`
}

// PlayerCurrency represents a player's currency balances
type PlayerCurrency struct {
	Gold  int `json:"gold"`
	Gems  int `json:"gems"`
	Tokens int `json:"tokens"`
}

// Transaction represents a shop transaction record
type Transaction struct {
	ID          string `json:"id"`
	PlayerID    string `json:"player_id"`
	ItemID      string `json:"item_id"`
	Quantity    int    `json:"quantity"`
	Price       int    `json:"price"`
	Currency    string `json:"currency"`
	Type        string `json:"type"` // buy, sell
	Timestamp   int64  `json:"timestamp"`
}

// NewShopAPI creates a new ShopAPI instance
func NewShopAPI(redisClient *redis.Client) *ShopAPI {
	return &ShopAPI{
		redisClient: redisClient,
	}
}

// ListItems returns all available items in the shop with optional filtering
func (api *ShopAPI) ListItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	// Get query parameters for filtering
	category := r.URL.Query().Get("category")
	rarity := r.URL.Query().Get("rarity")
	minLevel := r.URL.Query().Get("min_level")
	maxLevel := r.URL.Query().Get("max_level")
	currency := r.URL.Query().Get("currency")
	
	// Build cache key based on filters
	cacheKey := "shop:items:list"
	if category != "" {
		cacheKey += ":cat:" + category
	}
	if rarity != "" {
		cacheKey += ":rarity:" + rarity
	}
	
	// Try to get from cache first
	cachedItems, err := api.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(cachedItems))
		return
	}
	
	// Fetch items from database (placeholder - would come from DB)
	items := api.getShopItems()
	
	// Apply filters
	filteredItems := []Item{}
	for _, item := range items {
		if category != "" && item.Category != category {
			continue
		}
		if rarity != "" && item.Rarity != rarity {
			continue
		}
		if minLevel != "" {
			minLvl, _ := strconv.Atoi(minLevel)
			if item.RequiredLevel < minLvl {
				continue
			}
		}
		if maxLevel != "" {
			maxLvl, _ := strconv.Atoi(maxLevel)
			if item.RequiredLevel > maxLvl {
				continue
			}
		}
		if currency != "" && item.Currency != currency {
			continue
		}
		filteredItems = append(filteredItems, item)
	}
	
	// Cache the results for 5 minutes
	itemsJSON, _ := json.Marshal(filteredItems)
	api.redisClient.Set(ctx, cacheKey, itemsJSON, 5*time.Minute)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(filteredItems)
}

// GetItemDetails returns detailed information about a specific item
func (api *ShopAPI) GetItemDetails(w http.ResponseWriter, r *http.Request) {
	itemID := r.URL.Query().Get("id")
	if itemID == "" {
		http.Error(w, "Item ID is required", http.StatusBadRequest)
		return
	}
	
	ctx := r.Context()
	
	// Try to get from cache
	cacheKey := "shop:item:" + itemID
	cachedItem, err := api.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(cachedItem))
		return
	}
	
	// Fetch item from database
	item := api.getItemByID(itemID)
	if item.ID == "" {
		http.Error(w, "Item not found", http.StatusNotFound)
		return
	}
	
	// Cache for 1 hour
	itemJSON, _ := json.Marshal(item)
	api.redisClient.Set(ctx, cacheKey, itemJSON, 1*time.Hour)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(item)
}

// BuyItem processes a purchase from the shop
func (api *ShopAPI) BuyItem(w http.ResponseWriter, r *http.Request) {
	var req BuyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate request
	if req.PlayerID == "" || req.ItemID == "" {
		http.Error(w, "Player ID and Item ID are required", http.StatusBadRequest)
		return
	}
	
	if req.Quantity <= 0 {
		req.Quantity = 1
	}
	
	ctx := r.Context()
	
	// Check if player is banned
	if api.isPlayerBanned(req.PlayerID) {
		http.Error(w, "Player is banned", http.StatusForbidden)
		return
	}
	
	// Get item details
	item := api.getItemByID(req.ItemID)
	if item.ID == "" {
		http.Error(w, "Item not found", http.StatusNotFound)
		return
	}
	
	// Check if currency matches
	if req.Currency != "" && item.Currency != req.Currency {
		http.Error(w, "Currency mismatch", http.StatusBadRequest)
		return
	}
	
	// Calculate total price
	totalPrice := item.Price * req.Quantity
	
	// Check player's currency balance
	currency, err := api.getPlayerCurrency(ctx, req.PlayerID)
	if err != nil {
		http.Error(w, "Failed to get player currency", http.StatusInternalServerError)
		return
	}
	
	// Verify sufficient funds
	switch item.Currency {
	case "gold":
		if currency.Gold < totalPrice {
			http.Error(w, "Insufficient gold", http.StatusPaymentRequired)
			return
		}
	case "gems":
		if currency.Gems < totalPrice {
			http.Error(w, "Insufficient gems", http.StatusPaymentRequired)
			return
		}
	case "tokens":
		if currency.Tokens < totalPrice {
			http.Error(w, "Insufficient tokens", http.StatusPaymentRequired)
			return
		}
	default:
		http.Error(w, "Invalid currency type", http.StatusBadRequest)
		return
	}
	
	// Check if item is stackable for quantity limits
	if !item.Stackable && req.Quantity > 1 {
		http.Error(w, "Item is not stackable", http.StatusBadRequest)
		return
	}
	
	// Process the purchase (deduct currency, add item to inventory)
	err = api.processPurchase(ctx, req.PlayerID, item, req.Quantity, totalPrice)
	if err != nil {
		http.Error(w, "Failed to process purchase: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Record transaction
	transaction := Transaction{
		ID:        generateTransactionID(),
		PlayerID:  req.PlayerID,
		ItemID:    req.ItemID,
		Quantity:  req.Quantity,
		Price:     totalPrice,
		Currency:  item.Currency,
		Type:      "buy",
		Timestamp: time.Now().Unix(),
	}
	api.recordTransaction(ctx, transaction)
	
	// Return success response
	response := map[string]interface{}{
		"success":   true,
		"message":   "Purchase successful",
		"item":      item,
		"quantity":  req.Quantity,
		"total_cost": totalPrice,
		"currency":  item.Currency,
		"new_balance": api.getUpdatedBalance(currency, item.Currency, totalPrice),
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// SellItem processes selling an item back to the shop
func (api *ShopAPI) SellItem(w http.ResponseWriter, r *http.Request) {
	var req SellRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate request
	if req.PlayerID == "" || req.ItemID == "" {
		http.Error(w, "Player ID and Item ID are required", http.StatusBadRequest)
		return
	}
	
	if req.Quantity <= 0 {
		req.Quantity = 1
	}
	
	ctx := r.Context()
	
	// Check if player has the item in inventory
	inventory, err := api.getPlayerInventory(ctx, req.PlayerID)
	if err != nil {
		http.Error(w, "Failed to get inventory", http.StatusInternalServerError)
		return
	}
	
	// Find item in inventory
	var inventoryItem *InventoryItem
	for _, item := range inventory {
		if item.ItemID == req.ItemID {
			inventoryItem = &item
			break
		}
	}
	
	if inventoryItem == nil {
		http.Error(w, "Item not found in inventory", http.StatusNotFound)
		return
	}
	
	// Check quantity
	if inventoryItem.Quantity < req.Quantity {
		http.Error(w, "Insufficient quantity", http.StatusBadRequest)
		return
	}
	
	// Check if item is equipped (can't sell equipped items)
	if inventoryItem.Equipped {
		http.Error(w, "Cannot sell equipped items", http.StatusBadRequest)
		return
	}
	
	// Get item details for sell price
	item := api.getItemByID(req.ItemID)
	if item.ID == "" {
		http.Error(w, "Item not found", http.StatusNotFound)
		return
	}
	
	// Calculate sell price (usually 50% of buy price)
	sellPrice := item.SellPrice
	if sellPrice == 0 {
		sellPrice = item.Price / 2
	}
	totalSellPrice := sellPrice * req.Quantity
	
	// Process sale (remove item, add currency)
	err = api.processSale(ctx, req.PlayerID, req.ItemID, req.Quantity, totalSellPrice, item.Currency)
	if err != nil {
		http.Error(w, "Failed to process sale: "+err.Error(), http.StatusInternalServerError)
		return
	}
	
	// Record transaction
	transaction := Transaction{
		ID:        generateTransactionID(),
		PlayerID:  req.PlayerID,
		ItemID:    req.ItemID,
		Quantity:  req.Quantity,
		Price:     totalSellPrice,
		Currency:  item.Currency,
		Type:      "sell",
		Timestamp: time.Now().Unix(),
	}
	api.recordTransaction(ctx, transaction)
	
	// Return success response
	response := map[string]interface{}{
		"success":    true,
		"message":    "Item sold successfully",
		"item":       item,
		"quantity":   req.Quantity,
		"total_gain": totalSellPrice,
		"currency":   item.Currency,
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetInventory returns a player's current inventory
func (api *ShopAPI) GetInventory(w http.ResponseWriter, r *http.Request) {
	playerID := r.URL.Query().Get("player_id")
	if playerID == "" {
		http.Error(w, "Player ID is required", http.StatusBadRequest)
		return
	}
	
	ctx := r.Context()
	
	// Get inventory from cache or database
	inventory, err := api.getPlayerInventory(ctx, playerID)
	if err != nil {
		http.Error(w, "Failed to get inventory", http.StatusInternalServerError)
		return
	}
	
	// Enrich inventory items with full item details
	enrichedInventory := []map[string]interface{}{}
	for _, invItem := range inventory {
		item := api.getItemByID(invItem.ItemID)
		enrichedInventory = append(enrichedInventory, map[string]interface{}{
			"item":        item,
			"quantity":    invItem.Quantity,
			"equipped":    invItem.Equipped,
			"acquired_at": invItem.AcquiredAt,
		})
	}
	
	response := map[string]interface{}{
		"player_id": playerID,
		"items":     enrichedInventory,
		"total_items": len(enrichedInventory),
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetCurrency returns a player's current currency balances
func (api *ShopAPI) GetCurrency(w http.ResponseWriter, r *http.Request) {
	playerID := r.URL.Query().Get("player_id")
	if playerID == "" {
		http.Error(w, "Player ID is required", http.StatusBadRequest)
		return
	}
	
	ctx := r.Context()
	
	currency, err := api.getPlayerCurrency(ctx, playerID)
	if err != nil {
		http.Error(w, "Failed to get currency", http.StatusInternalServerError)
		return
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(currency)
}

// ListPremiumItems returns premium shop items (gems/tokens only)
func (api *ShopAPI) ListPremiumItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	cacheKey := "shop:premium:items"
	cachedItems, err := api.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(cachedItems))
		return
	}
	
	// Get premium items (gems or tokens currency)
	allItems := api.getShopItems()
	premiumItems := []Item{}
	
	for _, item := range allItems {
		if item.Currency == "gems" || item.Currency == "tokens" {
			premiumItems = append(premiumItems, item)
		}
	}
	
	// Cache for 5 minutes
	itemsJSON, _ := json.Marshal(premiumItems)
	api.redisClient.Set(ctx, cacheKey, itemsJSON, 5*time.Minute)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(premiumItems)
}

// BuyPremiumItem processes a premium item purchase (requires additional validation)
func (api *ShopAPI) BuyPremiumItem(w http.ResponseWriter, r *http.Request) {
	var req BuyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	
	// Validate request
	if req.PlayerID == "" || req.ItemID == "" {
		http.Error(w, "Player ID and Item ID are required", http.StatusBadRequest)
		return
	}
	
	ctx := r.Context()
	
	// Get item details
	item := api.getItemByID(req.ItemID)
	if item.ID == "" {
		http.Error(w, "Item not found", http.StatusNotFound)
		return
	}
	
	// Verify it's a premium item
	if item.Currency != "gems" && item.Currency != "tokens" {
		http.Error(w, "Item is not a premium item", http.StatusBadRequest)
		return
	}
	
	// Additional validation for premium purchases
	// Check purchase limits, verify payment method, etc.
	
	// Process premium purchase (similar to regular buy)
	api.BuyItem(w, r)
}

// ========== DATABASE HELPER FUNCTIONS ==========

// getShopItems returns all available shop items (mock data - would come from DB)
func (api *ShopAPI) getShopItems() []Item {
	// This would be fetched from PostgreSQL in production
	items := []Item{
		{
			ID:          "sword_001",
			Name:        "Iron Sword",
			Description: "A standard iron sword for beginners",
			Price:       100,
			Currency:    "gold",
			Category:    "weapon",
			Rarity:      "common",
			Level:       1,
			Stats: ItemStats{
				Attack: 10,
			},
			Stackable:     false,
			RequiredLevel: 1,
			SellPrice:     50,
		},
		{
			ID:          "health_potion_001",
			Name:        "Health Potion",
			Description: "Restores 50 HP",
			Price:       50,
			Currency:    "gold",
			Category:    "potion",
			Rarity:      "common",
			Level:       1,
			Stats:       ItemStats{},
			Stackable:    true,
			MaxStack:     99,
			RequiredLevel: 1,
			SellPrice:    25,
		},
		{
			ID:          "dragon_sword",
			Name:        "Dragon Sword",
			Description: "Legendary sword forged from dragon scales",
			Price:       1000,
			Currency:    "gems",
			Category:    "weapon",
			Rarity:      "legendary",
			Level:       50,
			Stats: ItemStats{
				Attack: 100,
				Crit:   15,
			},
			Stackable:     false,
			RequiredLevel: 50,
			SellPrice:     500,
		},
	}
	
	return items
}

// getItemByID returns a single item by its ID
func (api *ShopAPI) getItemByID(itemID string) Item {
	items := api.getShopItems()
	for _, item := range items {
		if item.ID == itemID {
			return item
		}
	}
	return Item{}
}

// getPlayerCurrency retrieves player's currency balances
func (api *ShopAPI) getPlayerCurrency(ctx context.Context, playerID string) (*PlayerCurrency, error) {
	// Try cache first
	cacheKey := "player:currency:" + playerID
	cached, err := api.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		var currency PlayerCurrency
		json.Unmarshal([]byte(cached), &currency)
		return &currency, nil
	}
	
	// Mock data - would fetch from DB
	currency := &PlayerCurrency{
		Gold:   1000,
		Gems:   100,
		Tokens: 50,
	}
	
	// Cache for 1 minute
	currencyJSON, _ := json.Marshal(currency)
	api.redisClient.Set(ctx, cacheKey, currencyJSON, 1*time.Minute)
	
	return currency, nil
}

// updatePlayerCurrency updates player's currency after transaction
func (api *ShopAPI) updatePlayerCurrency(ctx context.Context, playerID string, currencyType string, amount int, isDeduct bool) error {
	cacheKey := "player:currency:" + playerID
	
	// Get current currency
	currency, err := api.getPlayerCurrency(ctx, playerID)
	if err != nil {
		return err
	}
	
	// Update balance
	switch currencyType {
	case "gold":
		if isDeduct {
			currency.Gold -= amount
		} else {
			currency.Gold += amount
		}
	case "gems":
		if isDeduct {
			currency.Gems -= amount
		} else {
			currency.Gems += amount
		}
	case "tokens":
		if isDeduct {
			currency.Tokens -= amount
		} else {
			currency.Tokens += amount
		}
	}
	
	// Update cache
	currencyJSON, _ := json.Marshal(currency)
	api.redisClient.Set(ctx, cacheKey, currencyJSON, 1*time.Minute)
	
	// In production, also update database
	return nil
}

// getPlayerInventory retrieves player's inventory
func (api *ShopAPI) getPlayerInventory(ctx context.Context, playerID string) ([]InventoryItem, error) {
	cacheKey := "player:inventory:" + playerID
	cached, err := api.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		var inventory []InventoryItem
		json.Unmarshal([]byte(cached), &inventory)
		return inventory, nil
	}
	
	// Mock inventory data
	inventory := []InventoryItem{
		{
			ItemID:     "sword_001",
			Quantity:   1,
			Equipped:   true,
			AcquiredAt: time.Now().Unix(),
		},
		{
			ItemID:     "health_potion_001",
			Quantity:   5,
			Equipped:   false,
			AcquiredAt: time.Now().Unix(),
		},
	}
	
	// Cache for 30 seconds
	inventoryJSON, _ := json.Marshal(inventory)
	api.redisClient.Set(ctx, cacheKey, inventoryJSON, 30*time.Second)
	
	return inventory, nil
}

// processPurchase handles the complete purchase transaction
func (api *ShopAPI) processPurchase(ctx context.Context, playerID string, item Item, quantity int, totalPrice int) error {
	// Deduct currency
	err := api.updatePlayerCurrency(ctx, playerID, item.Currency, totalPrice, true)
	if err != nil {
		return err
	}
	
	// Add item to inventory
	err = api.addItemToInventory(ctx, playerID, item.ID, quantity)
	if err != nil {
		// Rollback currency if inventory update fails
		api.updatePlayerCurrency(ctx, playerID, item.Currency, totalPrice, false)
		return err
	}
	
	return nil
}

// processSale handles selling an item
func (api *ShopAPI) processSale(ctx context.Context, playerID string, itemID string, quantity int, totalPrice int, currency string) error {
	// Remove item from inventory
	err := api.removeItemFromInventory(ctx, playerID, itemID, quantity)
	if err != nil {
		return err
	}
	
	// Add currency
	err = api.updatePlayerCurrency(ctx, playerID, currency, totalPrice, false)
	if err != nil {
		return err
	}
	
	return nil
}

// addItemToInventory adds an item to player's inventory
func (api *ShopAPI) addItemToInventory(ctx context.Context, playerID string, itemID string, quantity int) error {
	cacheKey := "player:inventory:" + playerID
	
	// Get current inventory
	inventory, err := api.getPlayerInventory(ctx, playerID)
	if err != nil {
		return err
	}
	
	// Check if item already exists
	found := false
	for i, invItem := range inventory {
		if invItem.ItemID == itemID {
			inventory[i].Quantity += quantity
			found = true
			break
		}
	}
	
	// Add new item if not found
	if !found {
		inventory = append(inventory, InventoryItem{
			ItemID:     itemID,
			Quantity:   quantity,
			Equipped:   false,
			AcquiredAt: time.Now().Unix(),
		})
	}
	
	// Update cache
	inventoryJSON, _ := json.Marshal(inventory)
	api.redisClient.Set(ctx, cacheKey, inventoryJSON, 30*time.Second)
	
	// In production, update database
	return nil
}

// removeItemFromInventory removes an item from player's inventory
func (api *ShopAPI) removeItemFromInventory(ctx context.Context, playerID string, itemID string, quantity int) error {
	cacheKey := "player:inventory:" + playerID
	
	// Get current inventory
	inventory, err := api.getPlayerInventory(ctx, playerID)
	if err != nil {
		return err
	}
	
	// Find and update item
	for i, invItem := range inventory {
		if invItem.ItemID == itemID {
			inventory[i].Quantity -= quantity
			
			// Remove item if quantity becomes 0
			if inventory[i].Quantity <= 0 {
				inventory = append(inventory[:i], inventory[i+1:]...)
			}
			break
		}
	}
	
	// Update cache
	inventoryJSON, _ := json.Marshal(inventory)
	api.redisClient.Set(ctx, cacheKey, inventoryJSON, 30*time.Second)
	
	return nil
}

// recordTransaction saves a transaction record
func (api *ShopAPI) recordTransaction(ctx context.Context, transaction Transaction) {
	transactionKey := "transactions:" + transaction.PlayerID
	
	transactionJSON, _ := json.Marshal(transaction)
	api.redisClient.LPush(ctx, transactionKey, transactionJSON)
	api.redisClient.LTrim(ctx, transactionKey, 0, 99) // Keep last 100 transactions
	api.redisClient.Expire(ctx, transactionKey, 7*24*time.Hour) // Keep for 7 days
}

// isPlayerBanned checks if a player is banned
func (api *ShopAPI) isPlayerBanned(playerID string) bool {
	ctx := context.Background()
	_, err := api.redisClient.Get(ctx, "ban:"+playerID).Result()
	return err == nil
}

// getUpdatedBalance returns the updated balance after transaction
func (api *ShopAPI) getUpdatedBalance(currency *PlayerCurrency, currencyType string, amount int) int {
	switch currencyType {
	case "gold":
		return currency.Gold - amount
	case "gems":
		return currency.Gems - amount
	case "tokens":
		return currency.Tokens - amount
	default:
		return 0
	}
}

// generateTransactionID creates a unique transaction identifier
func generateTransactionID() string {
	return fmt.Sprintf("txn_%d_%s", time.Now().UnixNano(), uuid.New().String()[:8])
}