// internal/api/router.go
package api

import (
	"github.com/redis/go-redis/v9"
)

func SetupAdminRoutes(redisClient *redis.Client) {
	adminAPI := NewAdminAPI(redisClient)
	
	// Configurar rotas (usando o framework de sua preferência)
	// Exemplo com net/http padrão:
	
	// Rotas de moderação
	http.HandleFunc("/admin/kick", adminAPI.KickPlayer)
	http.HandleFunc("/admin/ban", adminAPI.BanPlayer)
	http.HandleFunc("/admin/unban", adminAPI.UnbanPlayer)
	http.HandleFunc("/admin/mute", adminAPI.MutePlayer)
	http.HandleFunc("/admin/unmute", adminAPI.UnmutePlayer)
	http.HandleFunc("/admin/warn", adminAPI.WarnPlayer)
	
	// Rotas de consulta
	http.HandleFunc("/admin/player-info", adminAPI.GetPlayerInfo)
	http.HandleFunc("/admin/server-stats", adminAPI.GetServerStats)
	http.HandleFunc("/admin/ban-list", adminAPI.GetBanList)
	http.HandleFunc("/admin/logs", adminAPI.GetAdminLogs)
	
	// Rotas de utilidades
	http.HandleFunc("/admin/announce", adminAPI.AnnounceToAll)
	http.HandleFunc("/admin/clear-chat", adminAPI.ClearChat)
	http.HandleFunc("/admin/teleport", adminAPI.TeleportPlayer)
	http.HandleFunc("/admin/give-item", adminAPI.GiveItem)
}