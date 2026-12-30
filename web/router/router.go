package router

import (
	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/api/admin"
	"github.com/Aone2233/nekomari/web/api/client"
	"github.com/Aone2233/nekomari/web/api/ipinfo"
	public_api "github.com/Aone2233/nekomari/web/api/public"
	"github.com/Aone2233/nekomari/web/api/terminal"
	"github.com/Aone2233/nekomari/web/filemanager"
	"github.com/Aone2233/nekomari/web/mcp"
	"github.com/Aone2233/nekomari/web/public"
	jsonRpc "github.com/Aone2233/nekomari/web/rpc/jsonrpc"
	"github.com/gin-gonic/gin"
)

// Register binds all HTTP, WebSocket, JSON-RPC and static frontend routes.
//
// 设计：JSON 类接口统一经声明式路由桥 jsonRpc.Bind 绑定到对应 RPC2 方法，
// 不再有 per-resource gin handler 层。仅二进制/流/重定向/特殊鉴权类接口保留为 REST handler。
func Register(r *gin.Engine) {
	r.Any("/ping", func(c *gin.Context) {
		c.String(200, "pong")
	})

	registerPublicRoutes(r)
	registerAgentRoutes(r)
	registerAdminRoutes(r)

	public.Static(r.Group("/"), func(handlers ...gin.HandlerFunc) {
		r.NoRoute(handlers...)
	})
}

// registerPublicRoutes 公开路由。JSON 读接口经 Bind 绑定到 public: 命名空间方法。
func registerPublicRoutes(r *gin.Engine) {
	// 非 JSON / 特殊流程，保留 REST handler。
	r.POST("/api/login", public_api.Login)
	r.GET("/api/logout", public_api.Logout)
	r.GET("/api/oauth", public_api.OAuth)
	r.GET("/api/oauth_callback", public_api.OAuthCallback)
	// 插件公开页面（visibility=public 的 iframe 页面），无需鉴权。
	r.GET("/api/plugin/:short/*filepath", public_api.ServePluginFile)
	// 短期文件预览令牌公开下载入口，供 Office 在线预览等服务端抓取。
	r.GET("/api/preview/client/:uuid/file/download", filemanager.PreviewDownload)
	r.HEAD("/api/preview/client/:uuid/file/download", filemanager.PreviewDownload)
	// /api/clients 是 WebSocket 端点（客户端发 "get"/"get <uuid>" 拉取在线列表与最新上报），
	// 非 JSON-RPC，保留为 WS handler。
	r.GET("/api/clients", api.GetClients)

	// IP 信息面板（第三方主题 LuminaPlus）：响应外壳是 {ok,data,meta} 而不是
	// RPC2 的 {status,message,data}，因此走独立的 REST handler 包，不做 Bind。
	// 公开读接口与 /api/admin 下的刷新接口共用同一个 handler，从而共用缓存。
	ipInfo := ipinfo.Default()
	r.GET("/api/public/ip-info/v1/status", ipInfo.Status)
	r.GET("/api/public/ip-info/v1/lookup", ipInfo.Lookup)
	r.GET("/api/public/ip-info/v1/latency", ipInfo.Latency)

	// JSON 接口 -> RPC2。
	r.GET("/api/me", jsonRpc.Bind("public:getMe", jsonRpc.WithRaw()))
	r.GET("/api/nodes", jsonRpc.Bind("public:getNodesInformation"))
	r.GET("/api/public", jsonRpc.Bind("public:getPublicSettings"))
	r.GET("/api/version", jsonRpc.Bind("public:getVersion"))
	r.GET("/api/recent/:uuid", jsonRpc.Bind("public:getClientRecentRecords", jsonRpc.WithPath("uuid")))
	r.GET("/api/records/load", jsonRpc.Bind("public:getRecordsByUUID", jsonRpc.WithQuery("uuid", "load_type", "hours")))
	r.GET("/api/records/ping", jsonRpc.Bind("public:getPingRecords", jsonRpc.WithQuery("uuid", "task_id", "hours")))
	r.GET("/api/task/ping", jsonRpc.Bind("public:getPublicPingTasks"))
	// CSV 下载需要自己的 Content-Type 与流式输出，不走 JSON 桥。
	r.GET("/api/records/load.csv", jsonRpc.LoadRecordsCSV)
	r.GET("/api/records/ping.csv", jsonRpc.PingRecordsCSV)

	// 可嵌入的状态徽章（shields 风格 SVG）。公开读接口：README 里贴图不需要登录，
	// 但隐藏节点对访客只回 n/a，见 api.Badge。
	r.GET("/api/badge/:uuid/status.svg", api.Badge)

	// Prometheus 文本导出端点。它不是 JSON-RPC：响应体是 exposition 格式而不是
	// {status,message,data}，且有自己的一套鉴权语义（见 api.PrometheusMetrics）。
	r.GET("/metrics", api.PrometheusMetrics)

	// JSON-RPC 直连入口。
	r.GET("/api/rpc2", jsonRpc.OnRpcRequest)
	r.POST("/api/rpc2", jsonRpc.OnRpcRequest)

	// MCP（Model Context Protocol）入口：把 RPC 注册表桥给 MCP 客户端，鉴权与权限完全复用
	// IdentityMiddleware + jsonrpc.CallFromGin。默认关闭（NEKOMARI_MCP=1 才响应），见 web/mcp。
	r.POST("/mcp", mcp.Handle)
}

// registerAgentRoutes agent（客户端）上报与拉取路由。
func registerAgentRoutes(r *gin.Engine) {
	// AutoDiscovery 注册使用独立的 Authorization key 鉴权，保留 REST handler。
	r.POST("/api/clients/register", client.RegisterClient)

	tokenAuthorized := r.Group("/api/clients", api.RequireRole(api.RoleAdmin, api.RoleClient))
	{
		// Agent 上报统一使用 v2 JSON-RPC。
		tokenAuthorized.GET("/v2/rpc", client.WebSocketV2RPC)
		tokenAuthorized.POST("/v2/rpc", client.UploadV2RPC)
		// File data uses a short-lived, raw HTTP stream opened by a file RPC.
		tokenAuthorized.GET("/transfer/:id", filemanager.AgentTransfer)
		tokenAuthorized.POST("/transfer/:id", filemanager.AgentTransfer)
		tokenAuthorized.GET("/terminal", terminal.EstablishConnection)
	}
}

// registerAdminRoutes 管理员路由。除二进制/流类外全部经 Bind 绑定到 admin: 命名空间方法。
func registerAdminRoutes(r *gin.Engine) {
	// Staff tiers may enter only the routes on `api.staffRoutes`; everything else
	// under /api/admin stays admin-only. Widening the whole group would have
	// opened theme install, backup download, 2FA and GeoIP refresh to a viewer,
	// because those are plain handlers whose only gate is this middleware.
	g := r.Group("/api/admin", api.RequireStaffTier())
	admin.RegisterPprofRoutes(g)
	keys := g.Group("/api-keys", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	})
	keys.GET("", jsonRpc.Bind("admin:listAPIKeys"))
	keys.POST("", jsonRpc.Bind("admin:createAPIKey"))
	keys.POST("/:id/rotate", jsonRpc.Bind("admin:rotateAPIKey", jsonRpc.WithPath("id")))
	keys.POST("/:id/revoke", jsonRpc.Bind("admin:revokeAPIKey", jsonRpc.WithPath("id")))

	// --- 二进制/流/重定向类，保留 REST handler ---
	// The archive holds every credential the panel stores.
	g.GET("/download/backup", api.RequireSensitive2FA(), admin.DownloadBackup)
	uploadHandler := admin.NewArchiveUploadHandler()
	uploadGroup := g.Group("/upload")
	{
		uploadGroup.POST("/init", uploadHandler.Init)
		uploadGroup.POST("/chunk", uploadHandler.Chunk)
		uploadGroup.POST("/merge", uploadHandler.Merge)
		uploadGroup.POST("/cancel", uploadHandler.Cancel)
	}
	g.GET("/test/geoip", jsonRpc.Bind("admin:testGeoip", jsonRpc.WithQuery("ip")))
	g.POST("/test/sendMessage", jsonRpc.Bind("admin:testSendMessage"))
	// IP 信息面板的手工刷新入口，与公开读接口共用缓存。
	g.POST("/ip-info/v1/refresh", ipinfo.Default().Refresh)
	g.POST("/update/mmdb", admin.UpdateMmdbGeoIP)
	g.POST("/update/user", admin.UpdateUser)
	g.PUT("/update/favicon", admin.UploadFavicon)
	g.POST("/update/favicon", admin.DeleteFavicon)

	// theme 的安装流程通过统一的分片上传接口；其余主题接口保留 REST handler。
	theme := g.Group("/theme")
	{
		theme.GET("/list", admin.ListThemes)
		theme.POST("/delete", admin.DeleteTheme)
		theme.GET("/set", admin.SetTheme)
		theme.POST("/update", admin.UpdateTheme)
		theme.POST("/import", admin.ImportTheme)
		theme.POST("/settings", admin.UpdateThemeSettings)
		theme.GET("/market/sources", admin.ListThemeMarketSources)
		theme.POST("/market/sources", admin.CreateThemeMarketSource)
		theme.PUT("/market/sources/:id", admin.UpdateThemeMarketSource)
		theme.DELETE("/market/sources/:id", admin.DeleteThemeMarketSource)
		theme.GET("/market/catalog", admin.ListThemeMarketCatalog)
		theme.POST("/market/install", admin.InstallThemeFromMarket)
	}

	// 2FA 含二维码 PNG / 敏感操作，保留 REST handler。
	twoFactor := g.Group("/2fa")
	{
		twoFactor.GET("/generate", admin.Generate2FA)
		twoFactor.POST("/enable", admin.Enable2FA)
		// 验证器丢失时的自救入口：密码作为二次验证，而不是当前的 TOTP。
		twoFactor.POST("/rebind", admin.Rebind2FA)
		twoFactor.POST("/disable", api.RequireSensitive2FA(), admin.Disable2FA)
	}

	// oauth2 绑定走重定向，保留 REST handler。
	// 绑定/解绑外部账号等于改动一项登录凭据：和 /2fa/disable、/task/exec 一样，
	// 必须有敏感操作 2FA（GET 从 query 读码，POST 从 query/头/体读码）。
	oauth2 := g.Group("/oauth2")
	{
		oauth2.GET("/bind", api.RequireSensitive2FA(), admin.BindingExternalAccount)
		oauth2.POST("/unbind", api.RequireSensitive2FA(), admin.UnbindExternalAccount)
	}

	// --- 以下全部 JSON -> RPC2 ---

	// tasks（远程执行）
	task := g.Group("/task")
	{
		task.GET("/all", jsonRpc.Bind("admin:getTasks"))
		task.POST("/exec", api.RequireSensitive2FA(), jsonRpc.Bind("admin:exec"))
		task.GET("/:task_id", jsonRpc.Bind("admin:getTaskById", jsonRpc.WithPath("task_id")))
		task.GET("/:task_id/result", jsonRpc.Bind("admin:getTaskResultsByTaskId", jsonRpc.WithPath("task_id")))
		task.GET("/:task_id/result/:uuid", jsonRpc.Bind("admin:getSpecificTaskResult", jsonRpc.WithPath("task_id", "uuid")))
		task.GET("/client/:uuid", jsonRpc.Bind("admin:getTasksByClientId", jsonRpc.WithPath("uuid")))
	}

	// settings
	settings := g.Group("/settings")
	{
		settings.GET("/", jsonRpc.Bind("admin:getSettings"))
		settings.POST("/", jsonRpc.Bind("admin:editSettings"))
		settings.GET("/xtermjs", jsonRpc.Bind("admin:getXtermjsSettings"))
		settings.POST("/xtermjs", jsonRpc.Bind("admin:setXtermjsSettings", jsonRpc.WithMessage("settings saved")))
		settings.POST("/oidc", jsonRpc.Bind("admin:setOidcProvider"))
		settings.GET("/oidc", jsonRpc.Bind("admin:getOidcProvider", jsonRpc.WithQuery("provider")))
		settings.POST("/message-sender", jsonRpc.Bind("admin:setMessageSenderProvider"))
		settings.GET("/message-sender", jsonRpc.Bind("admin:getMessageSenderProvider", jsonRpc.WithQuery("provider")))
	}

	// database storage inspection and maintenance
	databaseGroup := g.Group("/database")
	{
		databaseGroup.GET("/size", jsonRpc.Bind("admin:getDatabaseSize"))
		databaseGroup.POST("/vacuum", jsonRpc.Bind("admin:vacuumDatabase"))
	}

	// clients
	clientGroup := g.Group("/client")
	{
		clientGroup.POST("/add", jsonRpc.Bind("admin:addClient", jsonRpc.WithFlat()))
		clientGroup.GET("/list", jsonRpc.Bind("admin:listClients", jsonRpc.WithRaw()))
		clientGroup.GET("/:uuid", jsonRpc.Bind("admin:getClient", jsonRpc.WithPath("uuid"), jsonRpc.WithRaw()))
		clientGroup.POST("/:uuid/edit", jsonRpc.Bind("admin:editClient", jsonRpc.WithPath("uuid")))
		clientGroup.POST("/:uuid/remove", jsonRpc.Bind("admin:removeClient", jsonRpc.WithPath("uuid")))
		clientGroup.GET("/:uuid/token", jsonRpc.Bind("admin:getClientToken", jsonRpc.WithPath("uuid"), jsonRpc.WithFlat()))
		clientGroup.POST("/:uuid/token/rotate", jsonRpc.Bind("admin:rotateClientToken", jsonRpc.WithPath("uuid"), jsonRpc.WithFlat()))
		clientGroup.POST("/order", jsonRpc.Bind("admin:orderClients"))
		// RequestTerminal validates 2FA only when creating a new session. Reattach
		// requests are authenticated against the existing session owner so a short
		// network flap does not depend on the current TOTP window.
		clientGroup.GET("/:uuid/terminal", terminal.RequestTerminal)
		clientGroup.POST("/:uuid/file/upload", filemanager.Upload)
		clientGroup.GET("/:uuid/file/download", filemanager.Download)
		clientGroup.HEAD("/:uuid/file/download", filemanager.Download)
		clientGroup.GET("/:uuid/file/preview-token", filemanager.CreatePreviewToken)
	}

	// records
	record := g.Group("/record")
	{
		record.POST("/clear", jsonRpc.Bind("admin:clearRecords"))
		record.POST("/clear/all", jsonRpc.Bind("admin:clearAllRecords"))
	}

	// sessions
	session := g.Group("/session")
	{
		session.GET("/get", jsonRpc.Bind("admin:getSessions", jsonRpc.WithFlat()))
		session.POST("/remove", jsonRpc.Bind("admin:deleteSession"))
		session.POST("/remove/all", jsonRpc.Bind("admin:deleteAllSessions"))
	}

	// msg_type 是 admin:getLogs 早已支持的过滤参数（admin.system.go 的 BindParams 里有
	// MsgType 字段）；这里漏掉它时接口照常 200，只是筛选被静默忽略 —— 前端按类型筛日志
	// 看起来「没生效」，而服务端与网络面板都没有任何异常可看。
	g.GET("/logs", jsonRpc.Bind("admin:getLogs", jsonRpc.WithQuery("limit", "page", "msg_type")))

	// clipboard
	clipboardGroup := g.Group("/clipboard")
	{
		clipboardGroup.GET("/:id", jsonRpc.Bind("admin:getClipboard", jsonRpc.WithPath("id")))
		clipboardGroup.GET("", jsonRpc.Bind("admin:listClipboard"))
		clipboardGroup.POST("", jsonRpc.Bind("admin:createClipboard"))
		clipboardGroup.POST("/:id", jsonRpc.Bind("admin:updateClipboard", jsonRpc.WithPath("id")))
		clipboardGroup.POST("/remove", jsonRpc.Bind("admin:batchDeleteClipboard"))
		clipboardGroup.POST("/:id/remove", jsonRpc.Bind("admin:deleteClipboard", jsonRpc.WithPath("id")))
	}

	// plugins: 安装流程通过统一的分片上传接口，启停/列表/日志走 RPC2，市场对齐主题市场。
	pluginGroup := g.Group("/plugin")
	{
		pluginGroup.GET("/list", jsonRpc.Bind("admin:listPlugins"))
		pluginGroup.POST("/enabled", jsonRpc.Bind("admin:setPluginEnabled"))
		pluginGroup.GET("/logs", jsonRpc.Bind("admin:getPluginLogs", jsonRpc.WithQuery("short")))
		pluginGroup.GET("/market/sources", admin.ListPluginMarketSources)
		pluginGroup.POST("/market/sources", admin.CreatePluginMarketSource)
		pluginGroup.PUT("/market/sources/:id", admin.UpdatePluginMarketSource)
		pluginGroup.DELETE("/market/sources/:id", admin.DeletePluginMarketSource)
		pluginGroup.GET("/market/catalog", admin.ListPluginMarketCatalog)
		pluginGroup.POST("/market/install", admin.InstallPluginFromMarket)
		pluginGroup.POST("/delete", jsonRpc.Bind("admin:deletePlugin"))
		pluginGroup.GET("/configuration", jsonRpc.Bind("admin:getPluginConfiguration", jsonRpc.WithQuery("short")))
		pluginGroup.POST("/configuration", jsonRpc.Bind("admin:setPluginConfiguration"))
		// 插件注入的管理页面静态文件
		pluginGroup.GET("/:short/*filepath", admin.ServePluginFile)
	}

	// notifications
	notificationGroup := g.Group("/notification")
	{
		notificationGroup.GET("/offline", jsonRpc.Bind("admin:listOfflineNotifications"))
		notificationGroup.POST("/offline/edit", jsonRpc.Bind("admin:editOfflineNotification"))
		notificationGroup.POST("/offline/enable", jsonRpc.Bind("admin:enableOfflineNotification"))
		notificationGroup.POST("/offline/disable", jsonRpc.Bind("admin:disableOfflineNotification"))
		loadAlert := notificationGroup.Group("/load")
		{
			loadAlert.GET("/", jsonRpc.Bind("admin:getAllLoadNotifications"))
			loadAlert.POST("/add", jsonRpc.Bind("admin:addLoadNotification"))
			loadAlert.POST("/delete", jsonRpc.Bind("admin:deleteLoadNotification"))
			loadAlert.POST("/edit", jsonRpc.Bind("admin:editLoadNotification"))
			loadAlert.POST("/preview", jsonRpc.Bind("admin:previewLoadNotification"))
			loadAlert.POST("/test", jsonRpc.Bind("admin:testLoadNotification"))
		}
	}

	// ping tasks
	pingTask := g.Group("/ping")
	{
		pingTask.GET("/", jsonRpc.Bind("admin:getAllPingTasks"))
		pingTask.GET("/schedule-state", jsonRpc.Bind("admin:getPingScheduleState"))
		pingTask.POST("/add", jsonRpc.Bind("admin:addPingTask"))
		pingTask.POST("/delete", jsonRpc.Bind("admin:deletePingTask"))
		pingTask.POST("/edit", jsonRpc.Bind("admin:editPingTask"))
		pingTask.POST("/order", jsonRpc.Bind("admin:orderPingTask"))
		pingTask.POST("/diagnostic", jsonRpc.Bind("admin:getPinnedPingDiagnostic"))
		pingTask.POST("/unknowns", jsonRpc.Bind("admin:getProbeUnknowns"))
		// 目标预检：保存监测任务前先确认目标答应哪种协议（icmp/tcp）
		pingTask.POST("/netcheck", jsonRpc.Bind("admin:netcheck"))
	}
}
