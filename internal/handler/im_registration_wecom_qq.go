package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/im/qqbot"
	"github.com/Tencent/WeKnora/internal/im/wecom"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
)

// wecomRegistrar / qqbotRegistrar are the begin/poll pairs of the scan-to-create-bot
// flows for WeCom and QQ. They are interfaces so handlers can be tested without the network.
type wecomRegistrar interface {
	Begin(ctx context.Context) (*wecom.RegistrationBegin, error)
	Poll(ctx context.Context, deviceCode string) (*wecom.RegistrationPoll, error)
}

type qqbotRegistrar interface {
	Begin(ctx context.Context) (*qqbot.RegistrationBegin, error)
	Poll(ctx context.Context, deviceCode string) (*qqbot.RegistrationPoll, error)
}

// Stateless singletons: the device code travels with the browser session that
// started the flow.
var (
	wecomRegistration wecomRegistrar = wecom.NewRegistrationService()
	qqbotRegistration qqbotRegistrar = qqbot.NewRegistrationService()
)

// WeComStartRegistration starts a WeCom scan-to-create-bot flow.
// POST /api/v1/wecom/registration
//
// WeComStartRegistration godoc
// @Summary      企业微信扫码创建机器人：获取二维码
// @Description  发起企业微信「扫码创建智能机器人」，返回二维码内容与轮询用的 device_code（无请求体）
// @Tags         IM 渠道
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "qr_url + device_code + interval + expires_in"
// @Failure      502  {object}  map[string]interface{}  "企业微信服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /wecom/registration [post]
func (h *IMHandler) WeComStartRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	res, err := wecomRegistration.Begin(ctx)
	if err != nil {
		logger.Errorf(ctx, "[WeCom] Failed to start registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to start WeCom registration"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// WeComPollRegistration polls a WeCom scan-to-create-bot flow.
// POST /api/v1/wecom/registration/status
//
// WeComPollRegistration godoc
// @Summary      企业微信扫码创建机器人：轮询状态
// @Description  查询用户是否已在企业微信中确认；confirmed 时返回 bot_id / bot_secret
// @Tags         IM 渠道
// @Accept       json
// @Produce      json
// @Param        request  body      map[string]interface{}  true  "{device_code: string}"
// @Success      200      {object}  map[string]interface{}  "status: wait|scaned|confirmed|expired|failed"
// @Failure      400      {object}  map[string]interface{}  "请求参数错误"
// @Failure      502      {object}  map[string]interface{}  "企业微信服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /wecom/registration/status [post]
func (h *IMHandler) WeComPollRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	var req registrationStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "device_code is required"})
		return
	}

	res, err := wecomRegistration.Poll(ctx, req.DeviceCode)
	if err != nil {
		if errors.Is(err, wecom.ErrInvalidDeviceCode) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid device_code"})
			return
		}
		logger.Errorf(ctx, "[WeCom] Failed to poll registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to check WeCom registration status"})
		return
	}

	resp := gin.H{"status": res.Status}
	if res.Description != "" {
		resp["description"] = res.Description
	}
	if res.Status == wecom.RegistrationStatusConfirmed {
		resp["credentials"] = gin.H{"bot_id": res.BotID, "bot_secret": res.BotSecret}
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}

// QQBotStartRegistration starts a QQ scan-to-create-bot flow.
// POST /api/v1/qqbot/registration
//
// QQBotStartRegistration godoc
// @Summary      QQ 扫码创建机器人：获取二维码
// @Description  发起 QQ「扫码快速创建机器人」，返回二维码内容与轮询用的 device_code（无请求体）
// @Tags         IM 渠道
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "qr_url + device_code + interval + expires_in"
// @Failure      502  {object}  map[string]interface{}  "QQ 开放平台不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /qqbot/registration [post]
func (h *IMHandler) QQBotStartRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	res, err := qqbotRegistration.Begin(ctx)
	if err != nil {
		logger.Errorf(ctx, "[QQBot] Failed to start registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to start QQ registration"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// QQBotPollRegistration polls a QQ scan-to-create-bot flow.
// POST /api/v1/qqbot/registration/status
//
// QQBotPollRegistration godoc
// @Summary      QQ 扫码创建机器人：轮询状态
// @Description  查询用户是否已在 QQ 中确认；confirmed 时返回 app_id / client_secret
// @Tags         IM 渠道
// @Accept       json
// @Produce      json
// @Param        request  body      map[string]interface{}  true  "{device_code: string}"
// @Success      200      {object}  map[string]interface{}  "status: wait|confirmed|expired|failed"
// @Failure      400      {object}  map[string]interface{}  "请求参数错误"
// @Failure      502      {object}  map[string]interface{}  "QQ 开放平台不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /qqbot/registration/status [post]
func (h *IMHandler) QQBotPollRegistration(c *gin.Context) {
	ctx := c.Request.Context()
	var req registrationStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "device_code is required"})
		return
	}

	res, err := qqbotRegistration.Poll(ctx, req.DeviceCode)
	if err != nil {
		if errors.Is(err, qqbot.ErrInvalidDeviceCode) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid device_code"})
			return
		}
		logger.Errorf(ctx, "[QQBot] Failed to poll registration: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to check QQ registration status"})
		return
	}

	resp := gin.H{"status": res.Status}
	if res.Description != "" {
		resp["description"] = res.Description
	}
	if res.Status == qqbot.RegistrationStatusConfirmed {
		resp["credentials"] = gin.H{"app_id": res.AppID, "client_secret": res.ClientSecret}
	}
	c.JSON(http.StatusOK, gin.H{"data": resp})
}
