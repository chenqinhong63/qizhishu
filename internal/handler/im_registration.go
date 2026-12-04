package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/im/dingtalk"
	"github.com/Tencent/WeKnora/internal/im/feishu"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
)

// feishuRegistrar / dingtalkRegistrar are the begin/poll pairs of the scan-to-create-app
// flows. They are interfaces so handlers can be tested without the network.
type feishuRegistrar interface {
	Begin(ctx context.Context) (*feishu.RegistrationBegin, error)
	Poll(ctx context.Context, deviceCode string) (*feishu.RegistrationPoll, error)
}

type dingtalkRegistrar interface {
	Begin(ctx context.Context) (*dingtalk.RegistrationBegin, error)
	Poll(ctx context.Context, deviceCode string) (*dingtalk.RegistrationPoll, error)
}

// Singletons, like the WeChat QR service. They hold no per-flow state: the
// device_code travels with the browser session that started the flow.
var (
	feishuRegistration   feishuRegistrar   = feishu.NewRegistrationService()
	dingtalkRegistration dingtalkRegistrar = dingtalk.NewRegistrationService()
)

type registrationStatusRequest struct {
	DeviceCode string `json:"device_code" binding:"required"`
}

// FeishuStartRegistration starts a Feishu scan-to-create-app flow.
// POST /api/v1/feishu/registration
//
// FeishuStartRegistration godoc
// @Summary      飞书扫码创建机器人：获取二维码
// @Description  发起飞书「扫码一键创建应用」，返回二维码内容与轮询用的 device_code（无请求体）
// @Tags         IM 渠道
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "qr_url + device_code + interval + expires_in"
// @Failure      502  {object}  map[string]interface{}  "飞书服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /feishu/registration [post]
func (h *IMHandler) FeishuStartRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	res, err := feishuRegistration.Begin(ctx)
	if err != nil {
		logger.Errorf(ctx, "[Feishu] Failed to start registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to start Feishu registration"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// FeishuPollRegistration polls a Feishu scan-to-create-app flow.
// POST /api/v1/feishu/registration/status
//
// FeishuPollRegistration godoc
// @Summary      飞书扫码创建机器人：轮询状态
// @Description  查询用户是否已在飞书中确认；confirmed 时返回 app_id / app_secret
// @Tags         IM 渠道
// @Accept       json
// @Produce      json
// @Param        request  body      map[string]interface{}  true  "{device_code: string}"
// @Success      200      {object}  map[string]interface{}  "status: wait|confirmed|expired|denied|failed"
// @Failure      400      {object}  map[string]interface{}  "请求参数错误 / 国际版 Lark 租户"
// @Failure      502      {object}  map[string]interface{}  "飞书服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /feishu/registration/status [post]
func (h *IMHandler) FeishuPollRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	var req registrationStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "device_code is required"})
		return
	}

	res, err := feishuRegistration.Poll(ctx, req.DeviceCode)
	if err != nil {
		if errors.Is(err, feishu.ErrRegistrationLarkTenant) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "lark tenant is not supported by this flow", "code": "lark_tenant"})
			return
		}
		logger.Errorf(ctx, "[Feishu] Failed to poll registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to check Feishu registration status"})
		return
	}

	resp := gin.H{"status": res.Status}
	if res.Interval > 0 {
		resp["interval"] = res.Interval
	}
	if res.Description != "" {
		resp["description"] = res.Description
	}
	// Credentials only travel once the user has confirmed.
	if res.Status == feishu.RegistrationStatusConfirmed {
		resp["credentials"] = gin.H{"app_id": res.AppID, "app_secret": res.AppSecret}
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}

// DingTalkStartRegistration starts a DingTalk scan-to-create-app flow.
// POST /api/v1/dingtalk/registration
//
// DingTalkStartRegistration godoc
// @Summary      钉钉扫码创建机器人：获取二维码
// @Description  发起钉钉「扫码创建应用」，返回二维码内容与轮询用的 device_code（无请求体）
// @Tags         IM 渠道
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "qr_url + device_code + interval + expires_in"
// @Failure      502  {object}  map[string]interface{}  "钉钉服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /dingtalk/registration [post]
func (h *IMHandler) DingTalkStartRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	res, err := dingtalkRegistration.Begin(ctx)
	if err != nil {
		logger.Errorf(ctx, "[DingTalk] Failed to start registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to start DingTalk registration"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// DingTalkPollRegistration polls a DingTalk scan-to-create-app flow.
// POST /api/v1/dingtalk/registration/status
//
// DingTalkPollRegistration godoc
// @Summary      钉钉扫码创建机器人：轮询状态
// @Description  查询用户是否已在钉钉中确认；confirmed 时返回 client_id / client_secret
// @Tags         IM 渠道
// @Accept       json
// @Produce      json
// @Param        request  body      map[string]interface{}  true  "{device_code: string}"
// @Success      200      {object}  map[string]interface{}  "status: wait|confirmed|expired|failed"
// @Failure      400      {object}  map[string]interface{}  "请求参数错误"
// @Failure      502      {object}  map[string]interface{}  "钉钉服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /dingtalk/registration/status [post]
func (h *IMHandler) DingTalkPollRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	var req registrationStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "device_code is required"})
		return
	}

	res, err := dingtalkRegistration.Poll(ctx, req.DeviceCode)
	if err != nil {
		logger.Errorf(ctx, "[DingTalk] Failed to poll registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to check DingTalk registration status"})
		return
	}

	resp := gin.H{"status": res.Status}
	if res.Description != "" {
		resp["description"] = res.Description
	}
	if res.Status == dingtalk.RegistrationStatusConfirmed {
		resp["credentials"] = gin.H{"client_id": res.ClientID, "client_secret": res.ClientSecret}
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}
