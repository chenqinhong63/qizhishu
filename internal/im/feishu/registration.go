package feishu

// Scan-to-create-app registration for Feishu (OAuth 2.0 Device Authorization
// Grant, RFC 8628). It mirrors the protocol of the official
// github.com/larksuite/oapi-sdk-go/v3/scene/registration package, but is split
// into two stateless calls so an HTTP API can drive it from a browser:
//
//	Begin → POST {accounts}/oauth/v1/app/registration  action=begin
//	        returns device_code + a URL the user opens / scans in the Feishu app
//	Poll  → POST {accounts}/oauth/v1/app/registration  action=poll
//	        returns client_id / client_secret once the user confirmed
//
// After the user confirms, Feishu creates a self-built "PersonalAgent" app
// (bot capability included) and hands back its App ID / App Secret, so nobody
// has to open the developer console and copy credentials by hand.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/im"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const (
	// DefaultRegistrationBaseURL is where the registration protocol always
	// bootstraps, even for Lark tenants (the poll response tells us the brand).
	DefaultRegistrationBaseURL = "https://accounts.feishu.cn"

	registrationEndpoint = "/oauth/v1/app/registration"

	// registrationSource tags the QR URL so Feishu can tell where the request
	// came from. The "go-sdk/" prefix follows the official SDK's convention.
	registrationSource = "go-sdk/qizhishu"

	registrationDefaultInterval = 5
	registrationDefaultExpireIn = 600
	registrationRequestTimeout  = 15 * time.Second

	// Poll statuses returned to callers (same vocabulary as the WeChat flow
	// plus "denied" / "failed").
	RegistrationStatusWait      = "wait"
	RegistrationStatusConfirmed = "confirmed"
	RegistrationStatusExpired   = "expired"
	RegistrationStatusDenied    = "denied"
	RegistrationStatusFailed    = "failed"

	// BrandLark is the tenant_brand value for the international (Lark) cloud.
	BrandLark = "lark"
)

// registrationAppName / registrationAppDesc pre-fill the app-creation page.
// The user can still edit them before confirming.
const (
	registrationAppName = "企知枢助手"
	registrationAppDesc = "企知枢智能问答机器人：在飞书里直接向知识库提问"
)

// registrationScopes are the app-identity permissions the Feishu adapter needs
// (receive messages, reply as the bot, download attachments, stream cards).
var registrationScopes = []string{
	"im:message",
	"im:message.p2p_msg:readonly",
	"im:message.group_at_msg:readonly",
	"im:message:send_as_bot",
	"im:resource",
	"cardkit:card:write",
}

// registrationEvents are the events the adapter listens to.
var registrationEvents = []string{
	"im.message.receive_v1",
}

// ErrRegistrationLarkTenant is returned when the scanning account belongs to
// the international Lark cloud, which uses a separate platform (lark).
var ErrRegistrationLarkTenant = errors.New("feishu registration: scanned account is a Lark (international) tenant")

// RegistrationBegin is the result of starting a registration.
type RegistrationBegin struct {
	// QRURL is the text to render as a QR code (also openable as a link).
	QRURL string `json:"qr_url"`
	// DeviceCode is the opaque secret used to poll. It must stay with the
	// authenticated admin session that started the flow.
	DeviceCode string `json:"device_code"`
	// Interval is the recommended poll interval in seconds.
	Interval int `json:"interval"`
	// ExpiresIn is the lifetime of the QR code in seconds.
	ExpiresIn int `json:"expires_in"`
}

// RegistrationPoll is the result of one poll.
type RegistrationPoll struct {
	Status      string `json:"status"`
	AppID       string `json:"app_id,omitempty"`
	AppSecret   string `json:"app_secret,omitempty"`
	Interval    int    `json:"interval,omitempty"`
	Description string `json:"description,omitempty"`
}

// RegistrationService drives the Feishu scan-to-create-app flow.
type RegistrationService struct {
	client  *http.Client
	baseURL string
}

// NewRegistrationService returns a service that talks to the real Feishu
// accounts host through an SSRF-safe client.
func NewRegistrationService() *RegistrationService {
	return &RegistrationService{
		client: secutils.NewSSRFSafeHTTPClient(secutils.SSRFSafeHTTPClientConfig{
			Timeout:      registrationRequestTimeout,
			MaxRedirects: 3,
		}),
		baseURL: DefaultRegistrationBaseURL,
	}
}

// NewRegistrationServiceWithClient is for tests: it targets baseURL with the
// given client.
func NewRegistrationServiceWithClient(client *http.Client, baseURL string) *RegistrationService {
	return &RegistrationService{client: client, baseURL: strings.TrimRight(baseURL, "/")}
}

type registrationResponse struct {
	DeviceCode              string `json:"device_code"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	Interval                int    `json:"interval"`
	ExpireIn                int    `json:"expire_in"`
	ExpiresIn               int    `json:"expires_in"`

	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	UserInfo     *struct {
		OpenID      string `json:"open_id"`
		TenantBrand string `json:"tenant_brand"`
	} `json:"user_info"`

	Error     string `json:"error"`
	ErrorDesc string `json:"error_description"`
}

// post sends a form request. Feishu answers with JSON even on 4xx
// (authorization_pending is HTTP 400), so the status code is not an error.
func (s *RegistrationService) post(ctx context.Context, form url.Values) (*registrationResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+registrationEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request feishu registration: %w", err)
	}
	defer resp.Body.Close()

	body, err := im.ReadIMResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, fmt.Errorf("feishu registration returned empty body (HTTP %d)", resp.StatusCode)
	}
	var out registrationResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode feishu registration response (HTTP %d): %w", resp.StatusCode, err)
	}
	return &out, nil
}

// Begin starts a registration and returns the QR URL to show to the user.
func (s *RegistrationService) Begin(ctx context.Context) (*RegistrationBegin, error) {
	res, err := s.post(ctx, url.Values{
		"action":            {"begin"},
		"archetype":         {"PersonalAgent"},
		"auth_method":       {"client_secret"},
		"request_user_info": {"open_id"},
	})
	if err != nil {
		return nil, err
	}
	if res.Error != "" {
		return nil, fmt.Errorf("feishu registration begin: %s: %s", res.Error, res.ErrorDesc)
	}
	if res.DeviceCode == "" || res.VerificationURIComplete == "" {
		return nil, errors.New("feishu registration begin: response is missing device_code or verification URL")
	}

	qrURL, err := buildRegistrationQRURL(res.VerificationURIComplete)
	if err != nil {
		return nil, err
	}
	interval := res.Interval
	if interval <= 0 {
		interval = registrationDefaultInterval
	}
	expires := res.ExpireIn
	if expires <= 0 {
		expires = res.ExpiresIn
	}
	if expires <= 0 {
		expires = registrationDefaultExpireIn
	}
	return &RegistrationBegin{
		QRURL:      qrURL,
		DeviceCode: res.DeviceCode,
		Interval:   interval,
		ExpiresIn:  expires,
	}, nil
}

// Poll asks Feishu once whether the user has confirmed.
func (s *RegistrationService) Poll(ctx context.Context, deviceCode string) (*RegistrationPoll, error) {
	if strings.TrimSpace(deviceCode) == "" {
		return nil, errors.New("device_code is required")
	}
	res, err := s.post(ctx, url.Values{
		"action":      {"poll"},
		"device_code": {deviceCode},
	})
	if err != nil {
		return nil, err
	}

	if res.ClientID != "" && res.ClientSecret != "" {
		if res.UserInfo != nil && res.UserInfo.TenantBrand == BrandLark {
			return nil, ErrRegistrationLarkTenant
		}
		return &RegistrationPoll{
			Status:    RegistrationStatusConfirmed,
			AppID:     res.ClientID,
			AppSecret: res.ClientSecret,
		}, nil
	}

	switch res.Error {
	case "", "authorization_pending":
		return &RegistrationPoll{Status: RegistrationStatusWait}, nil
	case "slow_down":
		// RFC 8628: the client must add at least 5 seconds to its interval.
		return &RegistrationPoll{Status: RegistrationStatusWait, Interval: registrationDefaultInterval + 5}, nil
	case "expired_token":
		return &RegistrationPoll{Status: RegistrationStatusExpired}, nil
	case "access_denied":
		return &RegistrationPoll{Status: RegistrationStatusDenied}, nil
	default:
		return &RegistrationPoll{Status: RegistrationStatusFailed, Description: res.ErrorDesc}, nil
	}
}

// buildRegistrationQRURL decorates the verification URL with the app preset
// (name / description) and the permissions + event subscription the adapter
// needs, exactly like the official SDK does.
func buildRegistrationQRURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse verification url: %w", err)
	}
	q := u.Query()
	q.Set("from", "sdk")
	q.Set("tp", "sdk")
	q.Set("source", registrationSource)
	q.Set("name", registrationAppName)
	q.Set("desc", registrationAppDesc)

	addons, err := encodeRegistrationAddons()
	if err != nil {
		return "", err
	}
	q.Set("addons", addons)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// encodeRegistrationAddons returns the gzip + base64url JSON blob the
// confirmation page uses to pre-fill scopes and event subscriptions.
func encodeRegistrationAddons() (string, error) {
	payload := map[string]any{
		"scopes": map[string][]string{"tenant": registrationScopes},
		"events": map[string]any{"items": map[string][]string{"tenant": registrationEvents}},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal addons: %w", err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return "", fmt.Errorf("gzip addons: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("gzip addons: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}
