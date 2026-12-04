package routes

import (
	"github.com/smarttoken-foundry/stf/internal/handler"
	"github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
) {
	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		// 用户接口
		user := authenticated.Group("/user")
		{
			user.GET("/profile", h.User.GetProfile)
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			// 自助注销：标记账号为「已注销 + 不可用」，不做物理删除
			user.DELETE("", h.User.DeactivateAccount)
			user.GET("/aff", h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			// 实名认证（骨架实现）：状态查询 / 提交核验 / 自查记录
			// 强制时点为充值下单前，注册与登录不拦截。
			user.GET("/realname", h.Realname.GetStatus)
			user.POST("/realname", h.Realname.Submit)
			user.GET("/realname/records", h.Realname.ListMyRecords)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		// 代理商后台（role=agent；非代理商调用返回 403，见 handler.requireAgent）
		// 对应代理商控制台的七个板块：仪表盘 / 利润看板 / 定价管理 / 使用记录 / 用户管理 / 订单管理
		// （「公告」复用用户侧 /announcements，不单独开口子）
		agent := authenticated.Group("/agent")
		{
			agent.GET("/overview", h.Agent.AgentOverview)
			agent.GET("/dashboard", h.Agent.AgentDashboard)
			agent.GET("/profit", h.Agent.AgentProfit)
			agent.GET("/groups", h.Agent.AgentGroups)
			agent.PUT("/group-pricing", h.Agent.AgentUpdateGroupModelPricing)
			agent.GET("/usage", h.Agent.AgentUsage)
			agent.GET("/users", h.Agent.AgentSubUsers)
			agent.GET("/orders", h.Agent.AgentOrders)
			agent.POST("/attach", h.Agent.AgentAttach)
			agent.GET("/invite/:code", h.Agent.AgentInvitePreview)
			agent.GET("/wallet", h.Agent.AgentWallet)
			agent.POST("/wallet/withdrawals", h.Agent.AgentWithdrawalRequest)
			agent.GET("/wallet/withdrawals", h.Agent.AgentWithdrawals)
			agent.GET("/settlement", h.Agent.AgentSettlement)
			agent.GET("/settlement/export", h.Agent.AgentSettlementExport)
		}

		// 代理商下游系统接入（S2S）：接入令牌鉴权（非 JWT），令牌维度限速。
		// 下游系统用管理员交付的 sk-agent-* 令牌调用：建子用户 + 签发默认 Key（幂等）。
		agentS2S := v1.Group("/agent/s2s")
		agentS2S.Use(gin.HandlerFunc(middleware.AgentTokenAuth(h.Agent.ResolveAgentToken, 0)))
		{
			agentS2S.POST("/registered-users", h.Agent.S2SCreateRegisteredUser)
			agentS2S.GET("/registered-users/:external_user_id", h.Agent.S2SGetRegisteredUser)
			agentS2S.POST("/registered-users/:external_user_id/rotate-key", h.Agent.S2SRotateRegisteredKey)
		}

		// 桌面 Agent 一次授权（迁移 254）：
		//   - 授权页点「同意」需要登录态（在下方 authenticated 组）；
		//   - 兑换只凭一次性 code + device_id，所以放在无 JWT 的公共组。
		desktopPublic := v1.Group("/desktop")
		{
			desktopPublic.POST("/exchange", h.Agent.DesktopExchange)
		}

		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", h.APIKey.Create)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		// 桌面 Agent 授权确认（登录态）：授权页点「同意」时调用，签发一次性 code。
		desktopAuth := authenticated.Group("/desktop")
		{
			desktopAuth.POST("/authorize/consent", h.Agent.DesktopAuthorizeConsent)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/errors", h.Usage.ListErrors)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			// 账单「消费趋势」按 Key 拆分：top N + 「其他」合并桶，金额口径与账单一致
			usage.GET("/dashboard/api-keys-trend", h.Usage.DashboardAPIKeyTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.GET("/dashboard/today-tokens-trend", h.Usage.DashboardTodayTokensTrend)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 我的账单：余额明细账 / 账期对账单 / 多维拆分账单，导出由服务端生成 CSV。
		// 账期按北京时间切分；金额只露用户实付。
		billing := authenticated.Group("/billing")
		billing.Use(panelRateLimiter.Heavy())
		{
			billing.GET("/ledger", h.Billing.ListBalanceLedger)
			billing.GET("/ledger/export", h.Billing.ExportBalanceLedger)
			billing.GET("/statement", h.Billing.GetStatement)
			billing.GET("/statement/export", h.Billing.ExportStatement)
			billing.GET("/breakdown", h.Billing.GetBreakdown)
			billing.GET("/breakdown/export", h.Billing.ExportBreakdown)
			billing.GET("/bills", h.Billing.GetRunningBills)
			billing.GET("/bills/export", h.Billing.ExportRunningBills)
			billing.GET("/exports", h.Billing.ListExportJobs)
			billing.GET("/exports/:id/download", h.Billing.DownloadExportJob)
			billing.DELETE("/exports/:id", h.Billing.DeleteExportJob)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		// V2 passive views require feature on + mode=v2.
		monitorV2 := authenticated.Group("/channel-monitor-v2")
		monitorV2.Use(panelRateLimiter.Heavy())
		monitorV2.Use(channelMonitorModeV2Guard(settingService))
		{
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}
	}
}
