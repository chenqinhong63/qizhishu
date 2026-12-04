package wecom

// Scan-to-create-bot registration for WeCom (企业微信智能机器人). Two plain GET
// calls against work.weixin.qq.com, exposed as two stateless steps so an HTTP
// API can drive them from a browser:
//
//	Begin → GET /ai/qc/generate?source=...&plat=...  → scode + auth_url
//	Poll  → GET /ai/qc/query_result?scode=...        → status, and
//	        bot_info.botid / bot_info.secret once the user confirmed
//
// The user scans auth_url (rendered as a QR code) with the WeCom app and
// confirms; WeCom then creates a smart bot in long-connection mode and returns
// its Bot ID and Secret.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/im"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const (
	// DefaultRegistrationBaseURL is the WeCom host that serves the flow.
	DefaultRegistrationBaseURL = "https://work.weixin.qq.com"

	// registrationSource identifies this product to WeCom.
	registrationSource = "qizhishu"
	// registrationPlatform is the client platform code WeCom expects.
	registrationPlatform = "3"

	registrationInterval       = 3
	registrationExpiresIn      = 300
	registrationRequestTimeout = 15 * time.Second

	// Poll statuses returned to callers (same vocabulary as the other flows).
	RegistrationStatusWait      = "wait"
	RegistrationStatusScanned   = "scaned"
	RegistrationStatusConfirmed = "confirmed"
	RegistrationStatusExpired   = "expired"
	RegistrationStatusFailed    = "failed"
)

// scodePattern limits what we are willing to put into the query string.
var scodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ErrInvalidDeviceCode means the device code is malformed; it is a client error.
var ErrInvalidDeviceCode = errors.New("invalid device_code")

// RegistrationBegin is the result of starting a registration.
type RegistrationBegin struct {
	// QRURL is the text to render as a QR code (also openable as a link).
	QRURL string `json:"qr_url"`
	// DeviceCode is the opaque value used to poll (WeCom's "scode").
	DeviceCode string `json:"device_code"`
	// Interval is the recommended poll interval in seconds.
	Interval int `json:"interval"`
	// ExpiresIn is the lifetime of the QR code in seconds.
	ExpiresIn int `json:"expires_in"`
}

// RegistrationPoll is the result of one poll.
type RegistrationPoll struct {
	Status      string `json:"status"`
	BotID       string `json:"bot_id,omitempty"`
	BotSecret   string `json:"bot_secret,omitempty"`
	Description string `json:"description,omitempty"`
}

// RegistrationService drives the WeCom scan-to-create-bot flow.
type RegistrationService struct {
	client  *http.Client
	baseURL string
}

// NewRegistrationService returns a service that talks to the real WeCom host
// through an SSRF-safe client.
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
	ErrCode json.Number `json:"errcode"`
	ErrMsg  string      `json:"errmsg"`
	Data    struct {
		SCode   string `json:"scode"`
		AuthURL string `json:"auth_url"`
		Status  string `json:"status"`
		BotInfo struct {
			BotID  string `json:"botid"`
			Secret string `json:"secret"`
		} `json:"bot_info"`
	} `json:"data"`
}

func (s *RegistrationService) get(ctx context.Context, path string, query url.Values) (*registrationResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request wecom registration: %w", err)
	}
	defer resp.Body.Close()

	body, err := im.ReadIMResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var out registrationResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode wecom registration response (HTTP %d): %w", resp.StatusCode, err)
	}
	if code := out.ErrCode.String(); code != "" && code != "0" {
		return nil, fmt.Errorf("wecom registration %s: %s (errcode=%s)", path, out.ErrMsg, code)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wecom registration %s returned HTTP %d", path, resp.StatusCode)
	}
	return &out, nil
}

// Begin starts a registration and returns the QR URL to show to the user.
func (s *RegistrationService) Begin(ctx context.Context) (*RegistrationBegin, error) {
	res, err := s.get(ctx, "/ai/qc/generate", url.Values{
		"source": {registrationSource},
		"plat":   {registrationPlatform},
	})
	if err != nil {
		return nil, err
	}
	scode := strings.TrimSpace(res.Data.SCode)
	authURL := strings.TrimSpace(res.Data.AuthURL)
	if scode == "" || authURL == "" {
		return nil, errors.New("wecom registration generate: response is missing scode or auth_url")
	}
	if !scodePattern.MatchString(scode) {
		return nil, errors.New("wecom registration generate: unexpected scode format")
	}
	u, err := url.Parse(authURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("wecom registration generate: unexpected auth_url")
	}
	return &RegistrationBegin{
		QRURL:      authURL,
		DeviceCode: scode,
		Interval:   registrationInterval,
		ExpiresIn:  registrationExpiresIn,
	}, nil
}

// Poll asks WeCom once whether the user has confirmed.
func (s *RegistrationService) Poll(ctx context.Context, deviceCode string) (*RegistrationPoll, error) {
	scode := strings.TrimSpace(deviceCode)
	if !scodePattern.MatchString(scode) {
		return nil, ErrInvalidDeviceCode
	}
	res, err := s.get(ctx, "/ai/qc/query_result", url.Values{"scode": {scode}})
	if err != nil {
		return nil, err
	}

	switch strings.ToLower(strings.TrimSpace(res.Data.Status)) {
	case "success":
		botID := strings.TrimSpace(res.Data.BotInfo.BotID)
		secret := strings.TrimSpace(res.Data.BotInfo.Secret)
		if botID == "" || secret == "" {
			return &RegistrationPoll{Status: RegistrationStatusFailed, Description: "confirmed but credentials are missing"}, nil
		}
		return &RegistrationPoll{Status: RegistrationStatusConfirmed, BotID: botID, BotSecret: secret}, nil
	case "scaned", "scanned":
		return &RegistrationPoll{Status: RegistrationStatusScanned}, nil
	case "expired":
		return &RegistrationPoll{Status: RegistrationStatusExpired}, nil
	case "fail", "failed", "error", "denied", "rejected", "cancelled", "canceled":
		return &RegistrationPoll{Status: RegistrationStatusFailed}, nil
	default:
		// "init" (just generated), "pending" and any status we do not know yet
		// mean the user has not finished; the QR code's own lifetime ends the wait.
		return &RegistrationPoll{Status: RegistrationStatusWait}, nil
	}
}
