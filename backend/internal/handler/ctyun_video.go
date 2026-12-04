package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	pkghttputil "github.com/smarttoken-foundry/stf/internal/pkg/httputil"
	"github.com/smarttoken-foundry/stf/internal/pkg/ip"
	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// ──────────────────────────────────────────────────────────
// 天翼云视频模型（ctyun_video 平台）网关 handler。
//
// 客户端使用与上游完全同构的任务型协议：
//   POST /v1/contents/generations/tasks       创建视频任务
//   GET  /v1/contents/generations/tasks/{id}  查询任务（succeeded 时计费）
//   POST /v1/api/assets/upload                素材上传（透传不记账）
//   GET  /v1/api/assets/{id}                  查询素材（透传不记账）
//
// 相比 Grok 媒体转发大幅裁剪：无 OAuth/eligibility probe/分辨率按秒计费；
// 计费直接取查询响应的 usage.total_tokens 走分组 per-token 定价。
// ──────────────────────────────────────────────────────────

// CtyunVideoCreate 处理视频任务创建。
func (h *OpenAIGatewayHandler) CtyunVideoCreate(c *gin.Context) {
	h.handleCtyunVideo(c, service.CtyunVideoEndpointTaskCreate, "")
}

// CtyunVideoStatus 处理视频任务查询（succeeded 时按 usage 计费）。
func (h *OpenAIGatewayHandler) CtyunVideoStatus(c *gin.Context) {
	h.handleCtyunVideo(c, service.CtyunVideoEndpointTaskGet, c.Param("task_id"))
}

// CtyunAssetUpload 处理素材上传（透传不记账）。
func (h *OpenAIGatewayHandler) CtyunAssetUpload(c *gin.Context) {
	h.handleCtyunVideo(c, service.CtyunVideoEndpointAssetUpload, "")
}

// CtyunAssetGet 处理素材查询（透传不记账）。
func (h *OpenAIGatewayHandler) CtyunAssetGet(c *gin.Context) {
	h.handleCtyunVideo(c, service.CtyunVideoEndpointAssetGet, c.Param("asset_id"))
}

func ctyunVideoRequiredCapability(endpoint service.CtyunVideoEndpoint) service.OpenAIEndpointCapability {
	// 平台隔离已由 platformOverride=ctyun_video 保证（调度器只选天翼云账号），
	// 模型匹配交给 requestedModel；无需附加端点能力要求。
	_ = endpoint
	return ""
}

func (h *OpenAIGatewayHandler) handleCtyunVideo(
	c *gin.Context,
	endpoint service.CtyunVideoEndpoint,
	resourceID string,
) {
	requestStart := time.Now()
	streamStarted := false
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}

	var body []byte
	if endpoint.RequiresRequestBody() {
		var err error
		body, err = pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if maxErr, ok := extractMaxBytesError(err); ok {
				h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", buildBodyTooLargeMessage(maxErr.Limit))
				return
			}
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read request body")
			return
		}
		if len(body) == 0 {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
			return
		}
	}

	requestModel := service.ParseCtyunVideoRequest(body)
	reqLog := requestLogger(
		c,
		"handler.openai_gateway.ctyun_video",
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
		zap.String("endpoint", string(endpoint)),
		zap.String("model", requestModel),
	)
	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}

	if endpoint == service.CtyunVideoEndpointTaskCreate && strings.TrimSpace(requestModel) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	if endpoint == service.CtyunVideoEndpointTaskCreate {
		// 任务创建带用户 prompt：与 grok_media 媒体生成同规纳审。
		// 审核未启用时决策为 nil，此处零影响；启用后拦在调度与计费之前。
		if moderationBody := service.VideoTaskModerationBody(body); len(moderationBody) > 0 {
			decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIImages, requestModel, moderationBody)
			if decision != nil && !decision.AllowNextStage {
				h.openAISecurityAuditError(c, decision)
				return
			}
		}
	}
	if (endpoint == service.CtyunVideoEndpointTaskGet || endpoint == service.CtyunVideoEndpointAssetGet) &&
		strings.TrimSpace(resourceID) == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "resource id is required")
		return
	}

	setOpsRequestContext(c, requestModel, false)
	setOpsEndpointContext(c, "", int16(service.RequestTypeSync))

	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}

	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	service.SetOpsLatencyMs(c, service.OpsAuthLatencyMsKey, time.Since(requestStart).Milliseconds())

	userReleaseFunc, acquired := h.acquireResponsesUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog)
	if !acquired {
		return
	}
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(c.Request.Context(), apiKey)); err != nil {
		reqLog.Info("ctyun_video.billing_eligibility_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return
	}

	sessionSeed := body
	if len(sessionSeed) == 0 && strings.TrimSpace(resourceID) != "" {
		sessionSeed = []byte(resourceID)
	}
	sessionHash := h.gatewayService.GenerateExplicitSessionHash(c, sessionSeed)
	boundLookupAccountID := int64(0)
	if endpoint == service.CtyunVideoEndpointTaskGet {
		sessionHash = ctyunVideoLookupSessionHash(resourceID, subject.UserID, apiKey.ID)
		boundLookupAccountID, _ = h.gatewayService.ResolveCtyunVideoTaskAccount(
			c.Request.Context(), apiKey.GroupID, resourceID, subject.UserID, apiKey.ID,
		)
		if boundLookupAccountID <= 0 {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
			return
		}
	}

	requestCtx := c.Request.Context()
	failedAccountIDs := make(map[int64]struct{})
	var lastFailoverErr *service.UpstreamFailoverError
	switchCount := 0
	maxAccountSwitches := h.maxAccountSwitches
	if maxAccountSwitches <= 0 {
		maxAccountSwitches = 3
	}

	for {
		if failoverClientGone(c) {
			return
		}
		selection, scheduleDecision, err := h.gatewayService.SelectAccountWithSchedulerForCapability(
			requestCtx,
			apiKey.GroupID,
			"",
			sessionHash,
			requestModel,
			failedAccountIDs,
			service.OpenAIUpstreamTransportHTTPSSE,
			ctyunVideoRequiredCapability(endpoint),
			false,
			false,
			false,
			service.PlatformCtyunVideo,
		)
		if err != nil {
			if failoverClientGone(c) {
				return
			}
			if len(failedAccountIDs) == 0 {
				reqLog.Warn("ctyun_video.create_schedule_failed",
					zap.Any("group_id", apiKey.GroupID), zap.String("model", requestModel),
					zap.String("layer", scheduleDecision.Layer), zap.Int("candidates", scheduleDecision.CandidateCount),
					zap.Error(err))
				cls := classifyNoAccountErrorFromGin(c, h.gatewayService, apiKey, requestModel, requestModel, service.PlatformCtyunVideo)
				if !cls.ModelNotFound {
					markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				}
				h.errorResponse(c, cls.Status, cls.ErrType, cls.Message)
				return
			}
			if lastFailoverErr != nil {
				h.handleFailoverExhausted(c, lastFailoverErr, false)
			} else {
				h.errorResponse(c, http.StatusBadGateway, "api_error", "Upstream request failed")
			}
			return
		}
		if selection == nil || selection.Account == nil {
			if boundLookupAccountID > 0 {
				h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
			} else {
				h.errorResponse(c, http.StatusServiceUnavailable, "ctyun_video_no_eligible_account", "No eligible ctyun video accounts")
			}
			return
		}
		if boundLookupAccountID > 0 && selection.Account.ID != boundLookupAccountID {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
			return
		}

		account := selection.Account
		setOpsSelectedAccount(c, account.ID, account.Platform)
		accountReleaseFunc, slotResult := h.acquireResponsesAccountSlot(c, apiKey.GroupID, sessionHash, selection, false, &streamStarted, reqLog)
		if slotResult != openAISlotAcquireOK {
			return
		}

		result, fwdErr := func() (*service.OpenAIForwardResult, error) {
			defer func() {
				if accountReleaseFunc != nil {
					accountReleaseFunc()
				}
			}()
			return h.gatewayService.ForwardCtyunVideo(requestCtx, c, account, endpoint, resourceID, body, c.GetHeader("Content-Type"))
		}()

		if fwdErr != nil {
			var failoverErr *service.UpstreamFailoverError
			if errors.As(fwdErr, &failoverErr) && boundLookupAccountID == 0 {
				lastFailoverErr = failoverErr
				failedAccountIDs[account.ID] = struct{}{}
				switchCount++
				if switchCount >= maxAccountSwitches {
					h.handleFailoverExhausted(c, failoverErr, false)
					return
				}
				continue
			}
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, requestModel, false, nil)
			if !service.IsResponseCommitted(c) {
				h.errorResponse(c, http.StatusBadGateway, "upstream_error", "Upstream request failed")
			}
			reqLog.Warn("ctyun_video.forward_failed", zap.Int64("account_id", account.ID), zap.Error(fwdErr))
			return
		}

		h.gatewayService.ReportOpenAIAccountScheduleResult(account, requestModel, true, nil)

		// 创建成功：绑定任务归属账号 + 存计费模型快照（查询响应可能不回显客户端模型）。
		if endpoint == service.CtyunVideoEndpointTaskCreate && strings.TrimSpace(result.ResponseID) != "" {
			if bindErr := h.gatewayService.BindCtyunVideoTaskAccount(
				requestCtx, apiKey.GroupID, result.ResponseID, subject.UserID, apiKey.ID, account.ID,
			); bindErr != nil {
				reqLog.Warn("ctyun_video.bind_task_account_failed",
					zap.Int64("account_id", account.ID),
					zap.String("task_id", result.ResponseID),
					zap.Error(bindErr))
			}
			params := service.ParseVideoBillingRequestParams(body)
			pending := service.GrokVideoPendingBilling{
				Model:         requestModel,
				BillingModel:  requestModel,
				OriginalModel: clientRequestedModel(c, requestModel),
				// 计费发生在任务查询阶段（GET 请求体为空），定档要素只有创建这一刻
				// 能解析，必须随快照持久化：分辨率 / 时长决定档位，输入是否含视频决定
				// 档位是否带 +video 后缀。丢掉分辨率会让上游回执缺失时只能落最低档少收。
				HasVideoInput:          params.HasVideoInput,
				RequestResolution:      params.Resolution,
				RequestDurationSeconds: params.DurationSeconds,
				Ratio:                  params.Ratio,
				GenerateAudio:          params.GenerateAudio,
				Watermark:              params.Watermark,
			}
			if storeErr := h.gatewayService.StoreGrokVideoPendingBilling(
				requestCtx, service.StableCtyunVideoTaskID(result.ResponseID), subject.UserID, apiKey.ID, pending,
			); storeErr != nil {
				reqLog.Warn("ctyun_video.store_pending_billing_failed",
					zap.String("task_id", result.ResponseID), zap.Error(storeErr))
			}
		}

		// 查询成功且任务完成：一次性按 usage tokens 计费。
		if endpoint == service.CtyunVideoEndpointTaskGet && result.Usage.OutputTokens > 0 {
			taskID := strings.TrimSpace(resourceID)
			claimed, claimErr := h.gatewayService.ClaimCtyunVideoBilling(requestCtx, taskID, subject.UserID, apiKey.ID)
			if claimErr != nil {
				reqLog.Warn("ctyun_video.billing_claim_failed", zap.String("task_id", taskID), zap.Error(claimErr))
				return
			}
			if !claimed {
				reqLog.Debug("ctyun_video.billing_already_claimed", zap.String("task_id", taskID))
				return
			}
			// 计费模型优先用创建时的快照（客户端模型名），缺失则回退上游响应模型。
			if pending, loadErr := h.gatewayService.LoadGrokVideoPendingBilling(
				requestCtx, service.StableCtyunVideoTaskID(taskID), subject.UserID, apiKey.ID,
			); loadErr == nil && pending != nil {
				if m := firstNonEmptyString(pending.BillingModel, pending.Model, pending.OriginalModel); m != "" {
					result.Model = m
					result.BillingModel = m
				}
				// 定档 + 留档：上游实测分辨率优先（成本口径，且客户端未传 resolution 时
				// 上游会启用自有默认档），缺失才回退创建时留档的请求值，最后才落最低档。
				// 含视频输入（档位标签的 +video 那一半）也在同一函数内回填，避免漏写。
				// 审计留档（请求值 vs 实测值 + 定档来源）随 result 落到 usage_logs。
				service.ApplyVideoBillingResolutionFromSnapshot(result, pending)
			} else if m := firstNonEmptyString(result.BillingModel, result.UpstreamModel); m == "" {
				result.BillingModel = m
			}
			result.RequestID = service.StableCtyunVideoTaskID(taskID)
			h.recordCtyunVideoUsage(c, reqLog, apiKey, subject, subscription, account, result, body, taskID)
		}

		reqLog.Debug("ctyun_video.request_completed",
			zap.Int64("account_id", account.ID),
			zap.Int("switch_count", switchCount))
		return
	}
}

// recordCtyunVideoUsage 把视频 token 用量写入统一记账链路
// （复用 Grok 媒体的 submitOpenAIUsageRecordTask，失败时撤销计费 claim）。
func (h *OpenAIGatewayHandler) recordCtyunVideoUsage(
	c *gin.Context,
	reqLog *zap.Logger,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	subscription *service.UserSubscription,
	account *service.Account,
	result *service.OpenAIForwardResult,
	body []byte,
	taskID string,
) {
	userAgent := c.GetHeader("User-Agent")
	clientIP := ip.GetClientIP(c)
	sessionID := service.ExtractClientSessionID(c)
	inboundEndpoint := GetInboundEndpoint(c)
	upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)
	quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
	channelUsageFields := service.ChannelUsageFields{
		OriginalModel:      clientRequestedModel(c, result.Model),
		ChannelMappedModel: result.Model,
	}
	h.submitOpenAIUsageRecordTask(c.Request.Context(), result, func(ctx context.Context) {
		if err := h.gatewayService.RecordUsage(ctx, &service.OpenAIRecordUsageInput{
			Result:             result,
			APIKey:             apiKey,
			User:               apiKey.User,
			Account:            account,
			Subscription:       subscription,
			InboundEndpoint:    inboundEndpoint,
			UpstreamEndpoint:   upstreamEndpoint,
			UserAgent:          userAgent,
			IPAddress:          clientIP,
			RequestPayloadHash: service.HashUsageRequestPayload([]byte(taskID)),
			APIKeyService:      h.apiKeyService,
			QuotaPlatform:      quotaPlatform,
			SessionID:          sessionID,
			ChannelUsageFields: channelUsageFields,
		}); err != nil {
			reqLog.Error("ctyun_video.record_usage_failed",
				zap.String("task_id", taskID), zap.Error(err))
			if releaseErr := h.gatewayService.ReleaseCtyunVideoBilling(ctx, taskID, subject.UserID, apiKey.ID); releaseErr != nil {
				reqLog.Error("ctyun_video.release_billing_claim_failed", zap.Error(releaseErr))
			}
		} else {
			reqLog.Info("ctyun_video.usage_recorded",
				zap.String("task_id", taskID),
				zap.Int("total_tokens", result.Usage.OutputTokens),
				zap.String("billing_model", result.BillingModel))
		}
	})
}

func ctyunVideoLookupSessionHash(taskID string, userID, apiKeyID int64) string {
	return service.CtyunVideoLookupSessionHash(taskID, userID, apiKeyID)
}
