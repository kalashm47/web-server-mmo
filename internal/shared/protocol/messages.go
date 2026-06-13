// internal/shared/protocol/messages.go
package protocol

import (
	"encoding/json"
	"time"
)

// ========== BASE MESSAGE STRUCTURES ==========

// BaseMessage is the fundamental message structure for all communication
type BaseMessage struct {
	ID        string          `json:"id"`                 // Unique message ID
	Type      string          `json:"type"`               // Message type (e.g., "move", "attack")
	Version   int             `json:"version"`            // Protocol version
	Timestamp int64           `json:"timestamp"`          // Unix timestamp in milliseconds
	Data      json.RawMessage `json:"data,omitempty"`     // Message payload
	From      string          `json:"from,omitempty"`     // Sender ID
	To        string          `json:"to,omitempty"`       // Recipient ID (for direct messages)
	Sequence  int64           `json:"sequence,omitempty"` // Message sequence number
	Ack       bool            `json:"ack,omitempty"`      // Acknowledgement required
}

// ErrorMessage represents an error response
type ErrorMessage struct {
	Code      int    `json:"code"`               // Error code
	Message   string `json:"message"`            // Error description
	Details   string `json:"details,omitempty"`  // Additional error details
	Timestamp int64  `json:"timestamp"`          // Unix timestamp
}

// ========== AUTHENTICATION MESSAGES ==========

// LoginRequest represents a login request
type LoginRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	DeviceID  string `json:"device_id,omitempty"`
	Remember  bool   `json:"remember"`
}

// LoginResponse represents a login response
type LoginResponse struct {
	Success      bool   `json:"success"`
	Token        string `json:"token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresIn    int64  `json:"expires_in"` // Seconds until expiration
	UserID       string `json:"user_id,omitempty"`
	Username     string `json:"username,omitempty"`
	Message      string `json:"message,omitempty"`
}

// RegisterRequest represents a registration request
type RegisterRequest struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Class     string `json:"class"`
	Referral  string `json:"referral,omitempty"`
}

// RegisterResponse represents a registration response
type RegisterResponse struct {
	Success   bool   `json:"success"`
	UserID    string `json:"user_id,omitempty"`
	Message   string `json:"message,omitempty"`
	RequireVerification bool `json:"require_verification,omitempty"`
}

// LogoutRequest represents a logout request
type LogoutRequest struct {
	Token string `json:"token"`
}

// TokenRefreshRequest represents a token refresh request
type TokenRefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// TokenRefreshResponse represents a token refresh response
type TokenRefreshResponse struct {
	Token        string `json:"token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// ========== PLAYER MESSAGES ==========

// PlayerInfo represents player information
type PlayerInfo struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Level       int                    `json:"level"`
	Class       string                 `json:"class"`
	Race        string                 `json:"race"`
	Title       string                 `json:"title,omitempty"`
	Guild       string                 `json:"guild,omitempty"`
	HP          int                    `json:"hp"`
	MaxHP       int                    `json:"max_hp"`
	Mana        int                    `json:"mana"`
	MaxMana     int                    `json:"max_mana"`
	Experience  int                    `json:"experience"`
	ExperienceNext int                 `json:"experience_next"`
	Position    *Position              `json:"position,omitempty"`
	Status      string                 `json:"status"`
	LastActive  int64                  `json:"last_active,omitempty"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// PlayerStatsMessage represents player statistics
type PlayerStatsMessage struct {
	Strength     int `json:"strength"`
	Agility      int `json:"agility"`
	Intelligence int `json:"intelligence"`
	Vitality     int `json:"vitality"`
	Wisdom       int `json:"wisdom"`
	Defense      int `json:"defense"`
	MagicResist  int `json:"magic_resist"`
	Luck         int `json:"luck"`
	
	// Derived stats
	AttackPower  int `json:"attack_power"`
	SpellPower   int `json:"spell_power"`
	CriticalRate int `json:"critical_rate"`
	HitRate      int `json:"hit_rate"`
	DodgeRate    int `json:"dodge_rate"`
	BlockRate    int `json:"block_rate"`
}

// PlayerUpdateMessage represents a player update
type PlayerUpdateMessage struct {
	PlayerID     string                 `json:"player_id"`
	Updates      map[string]interface{} `json:"updates"`
	Timestamp    int64                  `json:"timestamp"`
}

// ========== MOVEMENT MESSAGES ==========

// Position represents a 3D position in the world
type Position struct {
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Z         float64 `json:"z"`
	ZoneID    string  `json:"zone_id"`
	Rotation  float64 `json:"rotation,omitempty"` // Facing angle in degrees
}

// Velocity represents movement velocity
type Velocity struct {
	DX        float64 `json:"dx"`         // Delta X per second
	DY        float64 `json:"dy"`         // Delta Y per second
	DZ        float64 `json:"dz"`         // Delta Z per second
	Speed     float64 `json:"speed"`      // Current speed
	IsSprinting bool   `json:"is_sprinting"`
}

// MoveMessage represents a player movement message
type MoveMessage struct {
	Position  *Position  `json:"position"`
	Velocity  *Velocity  `json:"velocity,omitempty"`
	Timestamp int64      `json:"timestamp"`
	Sequence  int64      `json:"sequence"`
}

// MoveAckMessage represents movement acknowledgement
type MoveAckMessage struct {
	Sequence  int64  `json:"sequence"`
	Position  *Position `json:"position"`
	Accepted  bool   `json:"accepted"`
	Reason    string `json:"reason,omitempty"`
}

// TeleportMessage represents a teleport request/response
type TeleportMessage struct {
	TargetZoneID string    `json:"target_zone_id"`
	TargetX      float64   `json:"target_x"`
	TargetY      float64   `json:"target_y"`
	TargetZ      float64   `json:"target_z"`
	Cost         int       `json:"cost,omitempty"`
	Cooldown     int64     `json:"cooldown,omitempty"` // Remaining cooldown in milliseconds
}

// ========== COMBAT MESSAGES ==========

// AttackMessage represents an attack action
type AttackMessage struct {
	TargetID   string `json:"target_id"`
	AbilityID  string `json:"ability_id,omitempty"`
	IsAutoAttack bool `json:"is_auto_attack"`
	Timestamp  int64  `json:"timestamp"`
}

// DamageMessage represents damage dealt/received
type DamageMessage struct {
	SourceID     string `json:"source_id"`
	TargetID     string `json:"target_id"`
	Amount       int    `json:"amount"`
	DamageType   string `json:"damage_type"`
	IsCritical   bool   `json:"is_critical"`
	IsGlancing   bool   `json:"is_glancing"`
	IsBlocked    bool   `json:"is_blocked"`
	IsDodged     bool   `json:"is_dodged"`
	IsMiss       bool   `json:"is_miss"`
	RemainingHP  int    `json:"remaining_hp"`
	Timestamp    int64  `json:"timestamp"`
}

// HealMessage represents healing
type HealMessage struct {
	SourceID    string `json:"source_id"`
	TargetID    string `json:"target_id"`
	Amount      int    `json:"amount"`
	IsCritical  bool   `json:"is_critical"`
	Overheal    int    `json:"overheal,omitempty"`
	RemainingHP int    `json:"remaining_hp"`
	Timestamp   int64  `json:"timestamp"`
}

// CastMessage represents a spell/ability cast
type CastMessage struct {
	AbilityID    string  `json:"ability_id"`
	TargetID     string  `json:"target_id,omitempty"`
	Position     *Position `json:"position,omitempty"`
	CastTime     int64   `json:"cast_time"` // Cast time in milliseconds
	ChannelTime  int64   `json:"channel_time,omitempty"`
	Interrupted  bool    `json:"interrupted,omitempty"`
}

// CombatStateMessage represents combat state updates
type CombatStateMessage struct {
	IsInCombat   bool   `json:"is_in_combat"`
	TargetID     string `json:"target_id,omitempty"`
	CombatTimer  int64  `json:"combat_timer,omitempty"` // Time remaining in combat
}

// DeathMessage represents player/entity death
type DeathMessage struct {
	EntityID     string `json:"entity_id"`
	EntityType   string `json:"entity_type"` // player, npc, monster
	KillerID     string `json:"killer_id,omitempty"`
	Position     *Position `json:"position"`
	Timestamp    int64  `json:"timestamp"`
}

// RespawnMessage represents respawn request/response
type RespawnMessage struct {
	Position     *Position `json:"position"`
	WaitTime     int64     `json:"wait_time,omitempty"` // Milliseconds to wait
	IsInstant    bool      `json:"is_instant"`
}

// ========== CHAT MESSAGES ==========

// ChatMessage represents a chat message
type ChatMessage struct {
	Channel    string   `json:"channel"`    // global, guild, party, whisper, etc.
	SenderID   string   `json:"sender_id"`
	SenderName string   `json:"sender_name"`
	Message    string   `json:"message"`
	Mentions   []string `json:"mentions,omitempty"`
	Emotes     []string `json:"emotes,omitempty"`
	Timestamp  int64    `json:"timestamp"`
}

// EmoteMessage represents an emote action
type EmoteMessage struct {
	SenderID   string `json:"sender_id"`
	SenderName string `json:"sender_name"`
	EmoteID    string `json:"emote_id"`
	TargetID   string `json:"target_id,omitempty"`
	Timestamp  int64  `json:"timestamp"`
}

// ChannelJoinMessage represents joining a chat channel
type ChannelJoinMessage struct {
	Channel    string `json:"channel"`
	Password   string `json:"password,omitempty"`
}

// ChannelLeaveMessage represents leaving a chat channel
type ChannelLeaveMessage struct {
	Channel string `json:"channel"`
}

// ========== INVENTORY MESSAGES ==========

// Item represents an inventory item
type Item struct {
	ID          string                 `json:"id"`
	ItemID      string                 `json:"item_id"`
	Name        string                 `json:"name"`
	Quantity    int                    `json:"quantity"`
	Slot        int                    `json:"slot"`
	Equipped    bool                   `json:"equipped"`
	Quality     string                 `json:"quality"`
	Icon        string                 `json:"icon"`
	Level       int                    `json:"level"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// InventoryMessage represents inventory state
type InventoryMessage struct {
	Items      []*Item `json:"items"`
	MaxSlots   int     `json:"max_slots"`
	FreeSlots  int     `json:"free_slots"`
	Gold       int     `json:"gold"`
	Gems       int     `json:"gems"`
}

// EquipItemMessage represents equipping an item
type EquipItemMessage struct {
	ItemID     string `json:"item_id"`
	Slot       string `json:"slot"` // equipment slot
	UnequipOld bool   `json:"unequip_old"`
}

// UnequipItemMessage represents unequipping an item
type UnequipItemMessage struct {
	Slot string `json:"slot"`
}

// UseItemMessage represents using an item
type UseItemMessage struct {
	ItemID     string `json:"item_id"`
	TargetID   string `json:"target_id,omitempty"`
	Quantity   int    `json:"quantity,omitempty"`
}

// PickupItemMessage represents picking up an item
type PickupItemMessage struct {
	ItemID     string    `json:"item_id"`
	Position   *Position `json:"position"`
}

// DropItemMessage represents dropping an item
type DropItemMessage struct {
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
}

// ========== SKILL MESSAGES ==========

// Skill represents a player skill
type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Level       int    `json:"level"`
	MaxLevel    int    `json:"max_level"`
	Icon        string `json:"icon"`
	Cooldown    int64  `json:"cooldown"`      // Current cooldown in milliseconds
	GlobalCooldown int64 `json:"global_cooldown"`
	ManaCost    int    `json:"mana_cost"`
	Range       float64 `json:"range"`
	CastTime    int64  `json:"cast_time"`
	Description string `json:"description"`
	IsPassive   bool   `json:"is_passive"`
}

// LearnSkillMessage represents learning a new skill
type LearnSkillMessage struct {
	SkillID string `json:"skill_id"`
	Cost    int    `json:"cost,omitempty"`
}

// SkillListMessage represents the list of player skills
type SkillListMessage struct {
	Skills []*Skill `json:"skills"`
}

// ========== QUEST MESSAGES ==========

// Quest represents a game quest
type Quest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"` // active, completed, failed
	Progress    int    `json:"progress"`
	Required    int    `json:"required"`
	Objective   string `json:"objective"`
	RewardGold  int    `json:"reward_gold"`
	RewardExp   int    `json:"reward_exp"`
	RewardItems []string `json:"reward_items,omitempty"`
}

// QuestUpdateMessage represents a quest update
type QuestUpdateMessage struct {
	QuestID    string `json:"quest_id"`
	Progress   int    `json:"progress"`
	Status     string `json:"status"`
	Objective  string `json:"objective,omitempty"`
}

// QuestCompleteMessage represents quest completion
type QuestCompleteMessage struct {
	QuestID    string   `json:"quest_id"`
	Rewards    []string `json:"rewards,omitempty"`
}

// ========== GUILD MESSAGES ==========

// GuildInfo represents guild information
type GuildInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Tag         string `json:"tag"`
	Level       int    `json:"level"`
	MemberCount int    `json:"member_count"`
	MaxMembers  int    `json:"max_members"`
	LeaderID    string `json:"leader_id"`
	LeaderName  string `json:"leader_name"`
	CreatedAt   int64  `json:"created_at"`
	Motd        string `json:"motd,omitempty"`
}

// GuildMember represents a guild member
type GuildMember struct {
	PlayerID   string `json:"player_id"`
	Name       string `json:"name"`
	Rank       string `json:"rank"`
	Level      int    `json:"level"`
	Class      string `json:"class"`
	IsOnline   bool   `json:"is_online"`
	JoinedAt   int64  `json:"joined_at"`
}

// GuildCreateMessage represents guild creation
type GuildCreateMessage struct {
	Name      string `json:"name"`
	Tag       string `json:"tag"`
	Signature string `json:"signature"`
}

// GuildInviteMessage represents guild invitation
type GuildInviteMessage struct {
	GuildID    string `json:"guild_id"`
	GuildName  string `json:"guild_name"`
	InviterID  string `json:"inviter_id"`
	InviterName string `json:"inviter_name"`
	InviteeID  string `json:"invitee_id"`
}

// GuildInviteResponse represents response to guild invitation
type GuildInviteResponse struct {
	Accept   bool   `json:"accept"`
	GuildID  string `json:"guild_id"`
}

// ========== PARTY MESSAGES ==========

// PartyInfo represents party information
type PartyInfo struct {
	ID          string        `json:"id"`
	LeaderID    string        `json:"leader_id"`
	LeaderName  string        `json:"leader_name"`
	Members     []*PartyMember `json:"members"`
	MaxSize     int           `json:"max_size"`
	LootMethod  string        `json:"loot_method"`
}

// PartyMember represents a party member
type PartyMember struct {
	PlayerID   string `json:"player_id"`
	Name       string `json:"name"`
	Level      int    `json:"level"`
	Class      string `json:"class"`
	HP         int    `json:"hp"`
	MaxHP      int    `json:"max_hp"`
	Mana       int    `json:"mana"`
	MaxMana    int    `json:"max_mana"`
	IsLeader   bool   `json:"is_leader"`
	IsOnline   bool   `json:"is_online"`
	Distance   float64 `json:"distance,omitempty"`
}

// PartyInviteMessage represents party invitation
type PartyInviteMessage struct {
	PartyID      string `json:"party_id"`
	InviterID    string `json:"inviter_id"`
	InviterName  string `json:"inviter_name"`
	InviteeID    string `json:"invitee_id"`
}

// PartyInviteResponse represents response to party invitation
type PartyInviteResponse struct {
	Accept  bool   `json:"accept"`
	PartyID string `json:"party_id"`
}

// PartyLeaveMessage represents leaving a party
type PartyLeaveMessage struct {
	PartyID string `json:"party_id"`
}

// PartyKickMessage represents kicking a party member
type PartyKickMessage struct {
	PartyID    string `json:"party_id"`
	TargetID   string `json:"target_id"`
}

// ========== WORLD MESSAGES ==========

// WorldStateMessage represents world state update
type WorldStateMessage struct {
	Timestamp   int64                  `json:"timestamp"`
	TimeOfDay   float64                `json:"time_of_day"` // 0-24
	Weather     string                 `json:"weather"`
	Players     []*PlayerInfo          `json:"players,omitempty"`
	NPCs        []*NPCInfo             `json:"npcs,omitempty"`
	Objects     []*WorldObjectInfo     `json:"objects,omitempty"`
}

// NPCInfo represents NPC information
type NPCInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Level     int       `json:"level"`
	HP        int       `json:"hp"`
	MaxHP     int       `json:"max_hp"`
	Position  *Position `json:"position"`
	IsHostile bool      `json:"is_hostile"`
	IsVendor  bool      `json:"is_vendor"`
}

// WorldObjectInfo represents world object information
type WorldObjectInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"` // chest, door, portal, resource
	Position  *Position `json:"position"`
	IsActive  bool      `json:"is_active"`
	Interactable bool   `json:"interactable"`
}

// ZoneInfoMessage represents zone information
type ZoneInfoMessage struct {
	ZoneID      string   `json:"zone_id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	PlayerCount int      `json:"player_count"`
	MaxPlayers  int      `json:"max_players"`
	IsPvP       bool     `json:"is_pvp"`
	IsSafeZone  bool     `json:"is_safe_zone"`
	Weather     string   `json:"weather"`
	TimeOfDay   float64  `json:"time_of_day"`
}

// ========== SHOP MESSAGES ==========

// ShopItem represents an item in the shop
type ShopItem struct {
	ItemID     string `json:"item_id"`
	Name       string `json:"name"`
	Price      int    `json:"price"`
	Currency   string `json:"currency"`
	Quantity   int    `json:"quantity"` // Available quantity (-1 for unlimited)
	RequiredLevel int `json:"required_level"`
	IsLimited  bool   `json:"is_limited"`
}

// ShopItemsMessage represents shop inventory
type ShopItemsMessage struct {
	ShopID   string      `json:"shop_id"`
	ShopName string      `json:"shop_name"`
	Items    []*ShopItem `json:"items"`
}

// BuyItemMessage represents buying an item
type BuyItemMessage struct {
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
	Currency string `json:"currency"`
}

// BuyItemResponse represents response to buy request
type BuyItemResponse struct {
	Success      bool   `json:"success"`
	Message      string `json:"message,omitempty"`
	ItemID       string `json:"item_id,omitempty"`
	Quantity     int    `json:"quantity,omitempty"`
	TotalCost    int    `json:"total_cost,omitempty"`
	RemainingGold int   `json:"remaining_gold,omitempty"`
}

// SellItemMessage represents selling an item
type SellItemMessage struct {
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
}

// ========== ADMIN MESSAGES ==========

// AdminKickMessage represents admin kick command
type AdminKickMessage struct {
	PlayerID string `json:"player_id"`
	Reason   string `json:"reason"`
}

// AdminBanMessage represents admin ban command
type AdminBanMessage struct {
	PlayerID string `json:"player_id"`
	Reason   string `json:"reason"`
	Duration int64  `json:"duration"` // Duration in hours (0 = permanent)
}

// AdminMuteMessage represents admin mute command
type AdminMuteMessage struct {
	PlayerID string `json:"player_id"`
	Reason   string `json:"reason"`
	Duration int64  `json:"duration"` // Duration in minutes
}

// AdminAnnouncement represents admin announcement
type AdminAnnouncement struct {
	Message   string `json:"message"`
	Type      string `json:"type"` // info, warning, error, success
	SenderID  string `json:"sender_id"`
	SenderName string `json:"sender_name"`
	Timestamp int64  `json:"timestamp"`
}

// AdminTeleportMessage represents admin teleport command
type AdminTeleportMessage struct {
	PlayerID   string  `json:"player_id"`
	TargetX    float64 `json:"target_x"`
	TargetY    float64 `json:"target_y"`
	TargetZ    float64 `json:"target_z"`
	TargetZone string  `json:"target_zone"`
}

// AdminGiveItemMessage represents admin give item command
type AdminGiveItemMessage struct {
	PlayerID string `json:"player_id"`
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
}

// ========== SYSTEM MESSAGES ==========

// HeartbeatMessage represents a heartbeat ping/pong
type HeartbeatMessage struct {
	Timestamp int64 `json:"timestamp"`
	Sequence  int64 `json:"sequence"`
}

// SystemMessage represents a system message
type SystemMessage struct {
	Type      string `json:"type"` // info, warning, error, maintenance
	Message   string `json:"message"`
	Timestamp int64  `json:"timestamp"`
}

// MaintenanceMessage represents maintenance notification
type MaintenanceMessage struct {
	Message     string `json:"message"`
	StartTime   int64  `json:"start_time"`
	EndTime     int64  `json:"end_time"`
	IsShutdown  bool   `json:"is_shutdown"`
}

// ========== HELPER FUNCTIONS ==========

// NewBaseMessage creates a new base message with default values
func NewBaseMessage(msgType string) *BaseMessage {
	return &BaseMessage{
		ID:        generateMessageID(),
		Type:      msgType,
		Version:   ProtocolVersion,
		Timestamp: time.Now().UnixMilli(),
		Sequence:  0,
		Ack:       false,
	}
}

// generateMessageID generates a unique message ID
func generateMessageID() string {
	return fmt.Sprintf("msg_%d_%s", time.Now().UnixNano(), randomString(8))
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

// MarshalMessage marshals a message with its data
func MarshalMessage(msgType string, data interface{}) ([]byte, error) {
	base := NewBaseMessage(msgType)
	
	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	
	base.Data = jsonData
	
	return json.Marshal(base)
}

// UnmarshalMessage unmarshals a base message and its data
func UnmarshalMessage(data []byte, target interface{}) (*BaseMessage, error) {
	var base BaseMessage
	if err := json.Unmarshal(data, &base); err != nil {
		return nil, err
	}
	
	if len(base.Data) > 0 && target != nil {
		if err := json.Unmarshal(base.Data, target); err != nil {
			return nil, err
		}
	}
	
	return &base, nil
}