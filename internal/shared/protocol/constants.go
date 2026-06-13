// internal/shared/protocol/constants.go
package protocol

import (
	"time"
)

// ========== GAME VERSION ==========

const (
	// GameVersion is the current version of the game
	GameVersion = "1.0.0"
	
	// ProtocolVersion is the current protocol version for network communication
	ProtocolVersion = 1
	
	// BuildNumber is the build number for this release
	BuildNumber = 1001
)

// ========== NETWORK CONSTANTS ==========

const (
	// WebSocket constants
	MaxWebSocketMessageSize = 4096      // Maximum WebSocket message size in bytes
	WebSocketReadBufferSize = 1024      // WebSocket read buffer size
	WebSocketWriteBufferSize = 1024     // WebSocket write buffer size
	
	// Connection constants
	ConnectionTimeout      = 30 * time.Second
	HeartbeatInterval      = 30 * time.Second
	HeartbeatTimeout       = 60 * time.Second
	MaxReconnectAttempts   = 5
	ReconnectBackoffBase   = 2 * time.Second
	ReconnectBackoffMax    = 30 * time.Second
	
	// Rate limiting
	RateLimitRequestsPerMinute = 100
	RateLimitBurstSize         = 20
	AdminRateLimitRequests     = 200
)

// ========== GAME WORLD CONSTANTS ==========

const (
	// World dimensions
	WorldWidth      = 10000.0  // World width in units
	WorldHeight     = 10000.0  // World height in units
	MaxZones        = 100      // Maximum number of zones
	MaxPlayersPerZone = 200    // Maximum players per zone
	
	// Movement constants
	BaseMovementSpeed   = 5.0    // Base movement speed units per second
	MaxMovementSpeed    = 20.0   // Maximum movement speed
	SprintMultiplier    = 1.5    // Sprint speed multiplier
	WalkMultiplier      = 0.5    // Walk speed multiplier
	
	// View distance
	ViewDistance        = 50.0   // How far players can see in units
	LoadDistance        = 100.0  // Distance to load chunks
	UnloadDistance      = 150.0  // Distance to unload chunks
	
	// Chunk system
	ChunkSize           = 100.0  // Size of each chunk in units
	ChunksPerZone       = 100    // Number of chunks per zone dimension
	
	// Teleport constants
	TeleportCooldown    = 10 * time.Second
	MaxTeleportDistance = 500.0  // Maximum teleport distance in units
)

// ========== PLAYER CONSTANTS ==========

const (
	// Player stats
	BaseHealth         = 100
	BaseMana           = 50
	BaseStamina        = 100
	MaxLevel           = 100
	ExpPerLevel        = 1000     // Base experience per level
	ExpCurveFactor     = 1.5      // Exponential curve factor for leveling
	
	// Stat limits
	MaxStrength        = 999
	MaxAgility         = 999
	MaxIntelligence    = 999
	MaxVitality        = 999
	MaxWisdom          = 999
	MaxDefense         = 999
	MaxMagicResist     = 999
	MaxLuck            = 999
	
	// Player status
	StatusOnline       = "online"
	StatusOffline      = "offline"
	StatusAway         = "away"
	StatusBusy         = "busy"
	StatusInCombat     = "combat"
	StatusCasting      = "casting"
	
	// Character classes
	ClassWarrior       = "warrior"
	ClassMage          = "mage"
	ClassRogue         = "rogue"
	ClassPriest        = "priest"
	ClassArcher        = "archer"
	ClassPaladin       = "paladin"
	ClassWarlock       = "warlock"
	ClassDruid         = "druid"
	
	// Character races
	RaceHuman          = "human"
	RaceElf            = "elf"
	RaceDwarf          = "dwarf"
	RaceOrc            = "orc"
	RaceUndead         = "undead"
)

// ========== COMBAT CONSTANTS ==========

const (
	// Damage types
	DamageTypePhysical  = "physical"
	DamageTypeMagical   = "magical"
	DamageTypeTrue      = "true"
	DamageTypeFire      = "fire"
	DamageTypeIce       = "ice"
	DamageTypeLightning = "lightning"
	DamageTypePoison    = "poison"
	DamageTypeShadow    = "shadow"
	DamageTypeHoly      = "holy"
	
	// Combat formulas
	BaseHitChance       = 0.95     // 95% base hit chance
	BaseCritChance      = 0.05     // 5% base critical chance
	BaseCritDamage      = 1.5      // 150% critical damage
	BaseDodgeChance     = 0.05     // 5% base dodge chance
	BaseBlockChance     = 0.05     // 5% base block chance
	BaseParryChance     = 0.05     // 5% base parry chance
	
	// Damage variance
	MinDamagePercent    = 0.8      // Minimum damage is 80% of base
	MaxDamagePercent    = 1.2      // Maximum damage is 120% of base
	GlancingBlowChance  = 0.1      // 10% chance for glancing blow
	GlancingBlowReduction = 0.5    // 50% damage reduction on glancing blow
	CrushingBlowChance  = 0.05     // 5% chance for crushing blow
	CrushingBlowBonus   = 1.5      // 150% damage on crushing blow
	
	// Combat ranges
	MeleeRange          = 3.0      // Melee attack range
	ShortRange          = 10.0     // Short range attacks
	MediumRange         = 25.0     // Medium range attacks
	LongRange           = 40.0     // Long range attacks
	MaxAttackRange      = 50.0     // Maximum attack range
	
	// Combat cooldowns
	GlobalCooldown      = 1500 * time.Millisecond  // 1.5 second GCD
	AutoAttackCooldown  = 2000 * time.Millisecond  // 2 seconds between auto attacks
	SkillCooldownBase   = 5000 * time.Millisecond  // 5 seconds base skill cooldown
	
	// Health regeneration
	HealthRegenInterval = 5 * time.Second
	HealthRegenPercent  = 0.05    // 5% HP regeneration every 5 seconds out of combat
	ManaRegenPercent    = 0.10    // 10% MP regeneration every 5 seconds out of combat
	CombatRegenPenalty  = 0.5     // 50% reduced regeneration in combat
)

// ========== INVENTORY CONSTANTS ==========

const (
	// Inventory limits
	DefaultInventorySize = 20
	MaxInventorySize     = 100
	MaxStackSize         = 99
	
	// Equipment slots
	SlotHead        = "head"
	SlotNeck        = "neck"
	SlotShoulders   = "shoulders"
	SlotBack        = "back"
	SlotChest       = "chest"
	SlotWrists      = "wrists"
	SlotHands       = "hands"
	SlotWaist       = "waist"
	SlotLegs        = "legs"
	SlotFeet        = "feet"
	SlotWeaponMain  = "weapon_main"
	SlotWeaponOff   = "weapon_off"
	SlotRanged      = "ranged"
	SlotRing1       = "ring1"
	SlotRing2       = "ring2"
	SlotTrinket1    = "trinket1"
	SlotTrinket2    = "trinket2"
	
	// Item quality/rarity
	QualityCommon    = "common"
	QualityRare      = "rare"
	QualityEpic      = "epic"
	QualityLegendary = "legendary"
	QualityMythic    = "mythic"
	
	// Item categories
	CategoryWeapon   = "weapon"
	CategoryArmor    = "armor"
	CategoryConsumable = "consumable"
	CategoryQuest    = "quest"
	CategoryCurrency = "currency"
	CategoryCrafting = "crafting"
	CategoryMount    = "mount"
	CategoryPet      = "pet"
	CategoryToy      = "toy"
)

// ========== ECONOMY CONSTANTS ==========

const (
	// Currency types
	CurrencyGold     = "gold"
	CurrencySilver   = "silver"
	CurrencyCopper   = "copper"
	CurrencyGems     = "gems"
	CurrencyTokens   = "tokens"
	
	// Currency conversion
	GoldToSilver     = 100
	SilverToCopper   = 100
	
	// Starting currency
	StartingGold     = 100
	StartingSilver   = 0
	StartingCopper   = 0
	StartingGems     = 10
	StartingTokens   = 0
	
	// Economy limits
	MaxGold          = 1000000
	MaxGems          = 100000
	MaxTokens        = 10000
	
	// Shop constants
	ShopBuybackPercent = 0.5   // Items sell for 50% of buy price
	AuctionHouseFee    = 0.05  // 5% auction house fee
	TradeCooldown      = 60 * time.Second
)

// ========== GUILD CONSTANTS ==========

const (
	// Guild ranks
	GuildRankLeader   = "leader"
	GuildRankOfficer  = "officer"
	GuildRankVeteran  = "veteran"
	GuildRankMember   = "member"
	GuildRankRecruit  = "recruit"
	
	// Guild limits
	MaxGuildMembers   = 500
	MaxGuildOfficers  = 10
	MinGuildMembers   = 5
	GuildCreateCost   = 1000
	GuildRenameCost   = 500
	
	// Guild levels
	GuildMaxLevel     = 10
	GuildExpPerLevel  = 10000
)

// ========== PARTY CONSTANTS ==========

const (
	// Party limits
	MaxPartySize      = 5
	MaxRaidSize       = 40
	MaxRaidGroups     = 8
	
	// Party roles
	RoleTank          = "tank"
	RoleHealer        = "healer"
	RoleDamageDealer  = "damage_dealer"
	RoleSupport       = "support"
	
	// Loot methods
	LootMethodFreeForAll = "free_for_all"
	LootMethodRoundRobin  = "round_robin"
	LootMethodMasterLoot  = "master_loot"
	LootMethodNeedBeforeGreed = "need_before_greed"
)

// ========== QUEST CONSTANTS ==========

const (
	// Quest types
	QuestTypeKill      = "kill"
	QuestTypeCollect   = "collect"
	QuestTypeDelivery  = "delivery"
	QuestTypeEscort    = "escort"
	QuestTypeExplore   = "explore"
	QuestTypeTalk      = "talk"
	QuestTypeDungeon   = "dungeon"
	QuestTypeRaid      = "raid"
	QuestTypeDaily     = "daily"
	
	// Quest status
	QuestStatusAvailable = "available"
	QuestStatusActive    = "active"
	QuestStatusCompleted = "completed"
	QuestStatusFailed    = "failed"
	QuestStatusAbandoned = "abandoned"
	
	// Quest limits
	MaxActiveQuests   = 25
	MaxDailyQuests    = 10
	DailyQuestReset   = 24 * time.Hour
)

// ========== SKILL CONSTANTS ==========

const (
	// Skill types
	SkillTypeActive    = "active"
	SkillTypePassive   = "passive"
	SkillTypeTalent    = "talent"
	
	// Skill targets
	SkillTargetSelf    = "self"
	SkillTargetEnemy   = "enemy"
	SkillTargetAlly    = "ally"
	SkillTargetArea    = "area"
	SkillTargetCone    = "cone"
	SkillTargetLine    = "line"
	
	// Skill ranks
	SkillRankNovice    = 1
	SkillRankExpert    = 2
	SkillRankMaster    = 3
	SkillRankGrandMaster = 4
)

// ========== SOCIAL CONSTANTS ==========

const (
	// Friend list limits
	MaxFriends        = 200
	MaxBlocked        = 100
	MaxIgnoreList     = 50
	
	// Chat channels
	ChannelGlobal     = "global"
	ChannelTrade      = "trade"
	ChannelLookingForGroup = "lfg"
	ChannelGuild      = "guild"
	ChannelParty      = "party"
	ChannelRaid       = "raid"
	ChannelSay        = "say"
	ChannelYell       = "yell"
	ChannelWhisper    = "whisper"
	ChannelEmote      = "emote"
	ChannelSystem     = "system"
	
	// Chat limits
	MaxChatMessageLength = 500
	ChatCooldownSeconds  = 2
	EmoteCooldownSeconds = 10
)

// ========== PVP CONSTANTS ==========

const (
	// PVP types
	PVPTypeNone       = 0
	PVPTypeFreeForAll = 1
	PVPTypeFaction    = 2
	PVPTypeArena      = 3
	PVPTypeBattleground = 4
	
	// Honor ranks
	HonorRankCivilian  = 0
	HonorRankPrivate   = 1
	HonorRankCorporal  = 2
	HonorRankSergeant  = 3
	HonorRankLieutenant = 4
	HonorRankCaptain   = 5
	HonorRankMajor     = 6
	HonorRankColonel   = 7
	HonorRankGeneral   = 8
	HonorRankWarlord   = 9
	HonorRankHighWarlord = 10
)

// ========== DUNGEON & RAID CONSTANTS ==========

const (
	// Difficulty levels
	DungeonNormal     = "normal"
	DungeonHeroic     = "heroic"
	DungeonMythic     = "mythic"
	
	RaidNormal        = "normal"
	RaidHeroic        = "heroic"
	RaidMythic        = "mythic"
	
	// Lockout periods
	DungeonLockout    = 1 * time.Hour
	HeroicLockout     = 24 * time.Hour
	RaidLockout       = 7 * 24 * time.Hour
)

// ========== CRAFTING CONSTANTS ==========

const (
	// Professions
	ProfessionMining   = "mining"
	ProfessionHerbalism = "herbalism"
	ProfessionSkinning  = "skinning"
	ProfessionBlacksmith = "blacksmith"
	ProfessionLeatherwork = "leatherwork"
	ProfessionTailoring  = "tailoring"
	ProfessionAlchemy    = "alchemy"
	ProfessionEnchanting = "enchanting"
	ProfessionJewelcraft = "jewelcraft"
	ProfessionInscription = "inscription"
	ProfessionCooking    = "cooking"
	ProfessionFishing    = "fishing"
	ProfessionFirstAid   = "first_aid"
	
	// Crafting limits
	MaxProfessions    = 2
	MaxCraftingSkills = 4
	MaxSkillLevel     = 300
)

// ========== MOUNT CONSTANTS ==========

const (
	// Mount speeds
	MountSpeedSlow    = 1.6   // 60% speed increase
	MountSpeedNormal  = 2.0   // 100% speed increase
	MountSpeedFast    = 2.8   // 180% speed increase
	MountSpeedEpic    = 3.2   // 220% speed increase
	
	// Mount types
	MountTypeGround   = "ground"
	MountTypeFlying   = "flying"
	MountTypeSwimming = "swimming"
	
	// Mount requirements
	MountMinLevel     = 20
	FlyingMinLevel    = 60
)

// ========== API ROUTES ==========

const (
	// API version
	APIVersion = "/api/v1"
	
	// Public routes
	RouteHealth        = "/health"
	RouteMetrics       = "/metrics"
	RouteReady         = "/ready"
	
	// Auth routes
	RouteLogin         = "/auth/login"
	RouteRegister      = "/auth/register"
	RouteLogout        = "/auth/logout"
	RouteRefresh       = "/auth/refresh"
	RouteVerify        = "/auth/verify"
	
	// Player routes
	RoutePlayer        = "/player"
	RoutePlayerProfile = "/player/profile"
	RoutePlayerStats   = "/player/stats"
	RoutePlayerInventory = "/player/inventory"
	RoutePlayerSkills  = "/player/skills"
	RoutePlayerQuests  = "/player/quests"
	
	// Guild routes
	RouteGuild         = "/guild"
	RouteGuildCreate   = "/guild/create"
	RouteGuildInvite   = "/guild/invite"
	RouteGuildKick     = "/guild/kick"
	RouteGuildLeave    = "/guild/leave"
	RouteGuildInfo     = "/guild/info"
	
	// Shop routes
	RouteShop          = "/shop"
	RouteShopItems     = "/shop/items"
	RouteShopBuy       = "/shop/buy"
	RouteShopSell      = "/shop/sell"
	RouteShopCurrency  = "/shop/currency"
	
	// Admin routes
	RouteAdmin         = "/admin"
	RouteAdminKick     = "/admin/kick"
	RouteAdminBan      = "/admin/ban"
	RouteAdminMute     = "/admin/mute"
	RouteAdminAnnounce = "/admin/announce"
	RouteAdminTeleport = "/admin/teleport"
	RouteAdminGiveItem = "/admin/give-item"
)

// ========== MESSAGE TYPES ==========

const (
	// Client to server messages
	MsgTypePing        = "ping"
	MsgTypePong        = "pong"
	MsgTypeMove        = "move"
	MsgTypeAttack      = "attack"
	MsgTypeCast        = "cast"
	MsgTypeChat        = "chat"
	MsgTypeEmote       = "emote"
	MsgTypeInteract    = "interact"
	MsgTypePickup      = "pickup"
	MsgTypeUseItem     = "use_item"
	MsgTypeEquipItem   = "equip_item"
	MsgTypeUnequipItem = "unequip_item"
	MsgTypeBuyItem     = "buy_item"
	MsgTypeSellItem    = "sell_item"
	MsgTypeJoinChannel = "join_channel"
	MsgTypeLeaveChannel = "leave_channel"
	MsgTypeCreateParty = "create_party"
	MsgTypeJoinParty   = "join_party"
	MsgTypeLeaveParty  = "leave_party"
	
	// Server to client messages
	MsgTypeWelcome     = "welcome"
	MsgTypeError       = "error"
	MsgTypePlayerJoin  = "player_join"
	MsgTypePlayerLeave = "player_leave"
	MsgTypePlayerMove  = "player_move"
	MsgTypePlayerAttack = "player_attack"
	MsgTypePlayerCast  = "player_cast"
	MsgTypePlayerDamaged = "player_damaged"
	MsgTypePlayerHealed = "player_healed"
	MsgTypePlayerDeath = "player_death"
	MsgTypePlayerLevel = "player_level"
	MsgTypeChatMessage = "chat_message"
	MsgTypeEmoteMessage = "emote_message"
	MsgTypeItemAcquired = "item_acquired"
	MsgTypeItemRemoved = "item_removed"
	MsgTypeCurrencyUpdate = "currency_update"
	MsgTypeQuestUpdate = "quest_update"
	MsgTypeSkillLearned = "skill_learned"
	MsgTypeAchievementUnlocked = "achievement_unlocked"
)

// ========== ERROR CODES ==========

const (
	// General errors (1000-1999)
	ErrCodeUnknown        = 1000
	ErrCodeNotFound       = 1001
	ErrCodeUnauthorized   = 1002
	ErrCodeForbidden      = 1003
	ErrCodeBadRequest     = 1004
	ErrCodeRateLimited    = 1005
	ErrCodeTimeout        = 1006
	
	// Authentication errors (2000-2999)
	ErrCodeInvalidToken   = 2000
	ErrCodeTokenExpired   = 2001
	ErrCodeInvalidCredentials = 2002
	ErrCodeUserBanned     = 2003
	ErrCodeAccountLocked  = 2004
	
	// Player errors (3000-3999)
	ErrCodePlayerNotFound = 3000
	ErrCodeInvalidLevel   = 3001
	ErrCodeInvalidClass   = 3002
	ErrCodeInventoryFull  = 3003
	ErrCodeItemNotFound   = 3004
	ErrCodeInsufficientGold = 3005
	ErrCodeInsufficientGems = 3006
	ErrCodeSkillNotLearned = 3007
	ErrCodeSkillCooldown  = 3008
	ErrCodeNotEnoughMana  = 3009
	
	// Combat errors (4000-4999)
	ErrCodeTargetNotFound = 4000
	ErrCodeOutOfRange     = 4001
	ErrCodeTargetInvalid  = 4002
	ErrCodeAlreadyInCombat = 4003
	ErrCodeCantAttack     = 4004
	ErrCodeCantCast       = 4005
	
	// World errors (5000-5999)
	ErrCodeZoneNotFound   = 5000
	ErrCodeZoneFull       = 5001
	ErrCodeInvalidPosition = 5002
	ErrCodeCantTeleport   = 5003
	
	// Social errors (6000-6999)
	ErrCodePlayerOffline  = 6000
	ErrCodeGuildNotFound  = 6001
	ErrCodeAlreadyInGuild = 6002
	ErrCodePartyNotFound  = 6003
	ErrCodePartyFull      = 6004
	ErrCodeAlreadyInParty = 6005
)

// ========== REDIS KEYS ==========

const (
	// Session keys
	RedisKeySession       = "session:"
	RedisKeyToken         = "token:"
	RedisKeyRefresh       = "refresh:"
	
	// Player keys
	RedisKeyPlayer        = "player:"
	RedisKeyPlayerOnline  = "player:online:"
	RedisKeyPlayerPos     = "player:pos:"
	RedisKeyPlayerStats   = "player:stats:"
	RedisKeyPlayerInventory = "player:inventory:"
	
	// World keys
	RedisKeyZone          = "zone:"
	RedisKeyZoneInstance  = "zone:instance:"
	RedisKeyChunk         = "chunk:"
	
	// Chat keys
	RedisKeyChatHistory   = "chat:history:"
	RedisKeyChatChannel   = "chat:channel:"
	
	// Guild keys
	RedisKeyGuild         = "guild:"
	RedisKeyGuildMembers  = "guild:members:"
	
	// Party keys
	RedisKeyParty         = "party:"
	
	// Rate limiting
	RedisKeyRateLimit     = "ratelimit:"
	RedisKeyBlocked       = "blocked:"
	
	// Cooldowns
	RedisKeyCooldown      = "cooldown:"
	
	// Anti-cheat
	RedisKeyCheatAlert    = "cheat:alert:"
	RedisKeyPlayerProfile = "cheat:profile:"
)

// ========== ENVIRONMENT CONSTANTS ==========

const (
	EnvDevelopment = "development"
	EnvStaging     = "staging"
	EnvProduction  = "production"
	
	DefaultServerPort = 8080
	DefaultRedisPort  = 6379
	DefaultDBPort     = 5432
)

// ========== TIMEOUT CONSTANTS ==========

const (
	DefaultReadTimeout  = 30 * time.Second
	DefaultWriteTimeout = 30 * time.Second
	DefaultIdleTimeout  = 120 * time.Second
	
	DBTimeout           = 10 * time.Second
	RedisTimeout        = 5 * time.Second
	HTTPTimeout         = 30 * time.Second
	
	ShutdownTimeout     = 30 * time.Second
	StartupTimeout      = 30 * time.Second
)

// ========== BATCH & LIMIT CONSTANTS ==========

const (
	DefaultPageSize     = 20
	MaxPageSize         = 100
	
	BatchSize           = 100
	MaxBatchSize        = 1000
	
	DefaultLimit        = 50
	MaxLimit            = 500
)

// ========== CACHE CONSTANTS ==========

const (
	CacheTTLShort       = 1 * time.Minute
	CacheTTLMedium      = 5 * time.Minute
	CacheTTLLong        = 30 * time.Minute
	CacheTTLVeryLong    = 1 * time.Hour
	
	CacheMaxSize        = 10000
	CacheCleanupInterval = 10 * time.Minute
)

// ========== DATABASE CONSTANTS ==========

const (
	DBMaxConnections    = 100
	DBMinConnections    = 10
	DBMaxIdleTime       = 30 * time.Minute
	DBMaxLifetime       = 1 * time.Hour
	DBHealthCheckPeriod = 1 * time.Minute
)

// ========== LOGGING CONSTANTS ==========

const (
	LogLevelDebug = "debug"
	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"
	LogLevelFatal = "fatal"
	
	MaxLogFileSize = 100 * 1024 * 1024 // 100MB
	MaxLogBackups  = 10
	MaxLogAge      = 30 // days
)

// ========== MONITORING CONSTANTS ==========

const (
	MetricsUpdateInterval = 15 * time.Second
	HealthCheckInterval   = 30 * time.Second
	
	PrometheusMetricsPath = "/metrics"
	HealthCheckPath       = "/health"
	ReadinessPath         = "/ready"
)