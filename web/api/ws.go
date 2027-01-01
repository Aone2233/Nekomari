package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/rpc"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
	"github.com/gin-gonic/gin"
)

var statusConnections = make(chan struct{}, 128)

// WithoutMessages drops what a node says is wrong with itself: that can name a path on the
// server, so only those who may see private nodes get it, as in common:getNodesLatestStatus.
// Everything that answers with whole reports needs it: /api/clients and /api/recent/:uuid.
// The agent writes the reason of a failed backup into both texts. Backup points into the stored
// report, which other connections are reading, so it is replaced and not written to.
func WithoutMessages(report v2.Report) v2.Report {
	report.Message = ""
	if report.Backup != nil {
		backup := *report.Backup
		backup.Message = ""
		report.Backup = &backup
	}
	return report
}

func GetClients(c *gin.Context) {
	select {
	case statusConnections <- struct{}{}:
		defer func() { <-statusConnections }()
	default:
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	// 升级到ws
	if !IsWebSocketUpgrade(c) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Require WebSocket upgrade"})
		return
	}
	initial := GetPrincipal(c)
	if initial == nil {
		initial = IdentifyPrincipal(c)
	}
	// Upgrade the HTTP connection to a WebSocket connection
	conn, err := UpgradeSafeConn(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Failed to upgrade to WebSocket." + err.Error()})
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)

	var principal *rpc.Principal
	var session accounts.SessionPrincipal
	// 请求
	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		var resp struct {
			Online []string             `json:"online"` // 已建立连接的客户端uuid列表
			Data   map[string]v2.Report `json:"data"`   // 最后上报的数据
		}

		resp.Online = []string{}
		resp.Data = map[string]v2.Report{}

		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		message := string(data)
		// Access can end while the connection is open: through a logout, a new password,
		// another role, the session's expiry. Each of these also ends the last lookup's
		// answer, so the message after it is identified again before anything is sent.
		if !session.Current() {
			principal, session = identifyPrincipal(c)
			if principal.Type != initial.Type || principal.APIKeyID != initial.APIKeyID || principal.UserUUID != initial.UserUUID || principal.ClientUUID != initial.ClientUUID {
				return
			}
		}
		isLogin := principal.CanReadPrivateNodes()
		private, configErr := config.GetAs[bool](config.PrivateSiteKey, false)
		if configErr != nil || (!isLogin && private && CheckShareKey(c) != nil) {
			return
		}
		hiddenMap, err := clients.HiddenClients()
		if err != nil {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))

		uuID := ""
		if message != "get" { // 非请求全部内容
			if strings.HasPrefix(message, "get ") {
				uuID = strings.TrimSpace(strings.TrimPrefix(message, "get "))
			} else {
				conn.WriteJSON(gin.H{"status": "error", "error": "Invalid message"})
				continue
			}
		}

		// 在线客户端uuid列表（WebSocket 与非 WebSocket）
		for _, key := range agent_runtime.GetAllOnlineUUIDs() {
			if !isLogin && hiddenMap[key] {
				continue
			}
			if uuID != "" && key != uuID {
				continue
			}
			resp.Online = append(resp.Online, key)
		}

		//过往节点数据信息
		for key, report := range agent_runtime.GetLatestReport() {
			if !isLogin && hiddenMap[key] {
				continue
			}
			if uuID != "" && key != uuID {
				continue
			}

			report.UUID = "" // 不暴露 uuid
			if report.CPU.Usage == 0 {
				report.CPU.Usage = 0.01
			}
			if isLogin {
				resp.Data[key] = *report
			} else {
				resp.Data[key] = WithoutMessages(*report)
			}
		}

		err = conn.WriteJSON(gin.H{"status": "success", "data": resp})
		if err != nil {
			return
		}
	}
}
