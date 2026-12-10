package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/gin-gonic/gin"
)

// telegramAPIBaseURL is the Telegram Bot API origin used by the token
// validation endpoint. It is a variable (not a constant) so tests can point it
// at a fake server; production code never changes it.
var telegramAPIBaseURL = "https://api.telegram.org"

// telegramValidateHTTPClient calls the Telegram Bot API for token validation.
// The 10s timeout bounds a single getMe call. Redirects are not followed: the
// bot token travels in the request URL, so a redirect to another host would
// leak it.
var telegramValidateHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// telegramBotIdentity is the subset of a Telegram Bot API getMe result the
// validation endpoint returns to the frontend.
type telegramBotIdentity struct {
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

// fetchTelegramBotIdentity calls getMe with the given bot token and returns
// the bot's public identity. The token is only ever sent to the Telegram Bot
// API origin. Transport and decode failures are reported as static errors:
// the raw error would embed the request URL, which contains the token, so it
// must never be logged or returned.
func fetchTelegramBotIdentity(ctx context.Context, token string) (telegramBotIdentity, error) {
	var identity telegramBotIdentity
	url := fmt.Sprintf("%s/bot%s/getMe", strings.TrimSuffix(telegramAPIBaseURL, "/"), token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return identity, errTelegramUnreachable
	}
	resp, err := telegramValidateHTTPClient.Do(req)
	if err != nil {
		return identity, errTelegramUnreachable
	}
	defer resp.Body.Close()
	// Distinguish Telegram-side failures from a bad token by status code
	// before looking at the body: a 5xx means Telegram itself is down and
	// must not be reported as an invalid token, and a 401 is the token
	// rejection even if the body is unparseable.
	if resp.StatusCode >= 500 {
		return identity, errTelegramUnreachable
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return identity, errTelegramInvalidToken
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return identity, errTelegramUnreachable
	}
	var apiResp struct {
		OK          bool                `json:"ok"`
		Result      telegramBotIdentity `json:"result"`
		ErrorCode   int                 `json:"error_code"`
		Description string              `json:"description"`
	}
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return identity, errTelegramUnreachable
	}
	if !apiResp.OK {
		return identity, errTelegramInvalidToken
	}
	return apiResp.Result, nil
}

// errTelegramInvalidToken marks a token the Telegram Bot API rejected
// (ok:false, e.g. 401 Unauthorized). It carries no token and no upstream
// description, so it is safe to surface to the caller verbatim.
var errTelegramInvalidToken = errors.New("invalid bot_token")

// errTelegramUnreachable marks a transport or decode failure talking to the
// Telegram Bot API. It is static on purpose: the underlying error embeds the
// request URL, which contains the bot token.
var errTelegramUnreachable = errors.New("failed to reach Telegram API")

// ValidateTelegramBotToken checks a Telegram bot token against the Bot API
// without creating a channel. POST /api/v1/im-channels/telegram/validate
//
// Request: {"bot_token": "<token from @BotFather>"}
// Success: 200 {"success": true, "data": {"valid": true, "username": "...", "first_name": "..."}}
// Invalid token: 400 {"error": "invalid bot_token"}
// Missing token: 400 {"error": "bot_token is required"}
// Telegram unreachable: 502 {"error": "failed to reach Telegram API"}
//
// The token is never logged and never appears in any response.
//
// ValidateTelegramBotToken godoc
// @Summary      校验 Telegram Bot Token
// @Description  用 Bot API getMe 校验 Bot Token 是否有效，不创建渠道
// @Tags         IM 渠道
// @Accept       json
// @Produce      json
// @Param        request  body      map[string]interface{}  true  "{bot_token: string}"
// @Success      200      {object}  map[string]interface{}  "valid + username + first_name"
// @Failure      400      {object}  map[string]interface{}  "请求参数错误 / Token 无效"
// @Failure      502      {object}  map[string]interface{}  "Telegram 服务不可用"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /im-channels/telegram/validate [post]
func (h *IMHandler) ValidateTelegramBotToken(c *gin.Context) {
	ctx := c.Request.Context()
	var req struct {
		BotToken string `json:"bot_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	token := strings.TrimSpace(req.BotToken)
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bot_token is required"})
		return
	}
	identity, err := fetchTelegramBotIdentity(ctx, token)
	if err != nil {
		if err == errTelegramInvalidToken {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid bot_token"})
			return
		}
		logger.Errorf(ctx, "[IM] Telegram token validation failed: %v", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to reach Telegram API"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"valid":      true,
			"username":   identity.Username,
			"first_name": identity.FirstName,
		},
	})
}
