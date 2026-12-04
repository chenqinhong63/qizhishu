package dingtalk

// Scan-to-create-app registration for DingTalk (device-flow style). Three
// calls against oapi.dingtalk.com, exposed here as two stateless steps so an
// HTTP API can drive them from a browser:
//
//	Begin → POST /app/registration/init   {"source": ...}   → nonce
//	        POST /app/registration/begin  {"nonce": ...}    → device_code + URL
//	Poll  → POST /app/registration/poll   {"device_code"}   → status, and
//	        client_id / client_secret once the user confirmed
//
// After the user confirms in the DingTalk app, DingTalk creates an app with
// the bot capability in Stream mode and returns its Client ID / Client Secret.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/im"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const (
	// DefaultRegistrationBaseURL is the DingTalk open API host.
	DefaultRegistrationBaseURL = "https://oapi.dingtalk.com"

	// registrationSource identifies this product to DingTalk.
	registrationSource = "qizhishu"

	registrationDefaultInterval = 3
	registrationMinInterval     = 2
	registrationDefaultExpireIn = 7200
	registrationRequestTimeout  = 15 * time.Second

	// Poll statuses returned to callers (same vocabulary as the WeChat and
	// Feishu flows).
	RegistrationStatusWait      = "wait"
	RegistrationStatusConfirmed = "confirmed"
	RegistrationStatusExpired   = "expired"
	RegistrationStatusFailed    = "failed"
)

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
	Status       string `json:"status"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	Description  string `json:"description,omitempty"`
}

// RegistrationService drives the DingTalk scan-to-create-app flow.
type RegistrationService struct {
	client  *http.Client
	baseURL string
}

// NewRegistrationService returns a service that talks to the real DingTalk
// host through an SSRF-safe client.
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

	Nonce string `json:"nonce"`

	DeviceCode              string `json:"device_code"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`

	Status       string `json:"status"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	FailReason   string `json:"fail_reason"`
}

func (s *RegistrationService) post(ctx context.Context, path string, payload map[string]string) (*registrationResponse, error) {
	reqBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+path, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request dingtalk registration: %w", err)
	}
	defer resp.Body.Close()

	body, err := im.ReadIMResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var out registrationResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode dingtalk registration response (HTTP %d): %w", resp.StatusCode, err)
	}
	if code := out.ErrCode.String(); code != "" && code != "0" {
		return nil, fmt.Errorf("dingtalk registration %s: %s (errcode=%s)", path, out.ErrMsg, code)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dingtalk registration %s returned HTTP %d", path, resp.StatusCode)
	}
	return &out, nil
}

// Begin starts a registration and returns the QR URL to show to the user.
func (s *RegistrationService) Begin(ctx context.Context) (*RegistrationBegin, error) {
	initRes, err := s.post(ctx, "/app/registration/init", map[string]string{"source": registrationSource})
	if err != nil {
		return nil, err
	}
	nonce := strings.TrimSpace(initRes.Nonce)
	if nonce == "" {
		return nil, errors.New("dingtalk registration init: response is missing nonce")
	}

	res, err := s.post(ctx, "/app/registration/begin", map[string]string{"nonce": nonce})
	if err != nil {
		return nil, err
	}
	deviceCode := strings.TrimSpace(res.DeviceCode)
	qrURL := strings.TrimSpace(res.VerificationURIComplete)
	if deviceCode == "" || qrURL == "" {
		return nil, errors.New("dingtalk registration begin: response is missing device_code or verification URL")
	}

	interval := res.Interval
	if interval <= 0 {
		interval = registrationDefaultInterval
	}
	if interval < registrationMinInterval {
		interval = registrationMinInterval
	}
	expires := res.ExpiresIn
	if expires <= 0 {
		expires = registrationDefaultExpireIn
	}
	return &RegistrationBegin{
		QRURL:      qrURL,
		DeviceCode: deviceCode,
		Interval:   interval,
		ExpiresIn:  expires,
	}, nil
}

// Poll asks DingTalk once whether the user has confirmed.
func (s *RegistrationService) Poll(ctx context.Context, deviceCode string) (*RegistrationPoll, error) {
	if strings.TrimSpace(deviceCode) == "" {
		return nil, errors.New("device_code is required")
	}
	res, err := s.post(ctx, "/app/registration/poll", map[string]string{"device_code": deviceCode})
	if err != nil {
		return nil, err
	}

	switch strings.ToUpper(strings.TrimSpace(res.Status)) {
	case "SUCCESS":
		clientID := strings.TrimSpace(res.ClientID)
		clientSecret := strings.TrimSpace(res.ClientSecret)
		if clientID == "" || clientSecret == "" {
			return &RegistrationPoll{Status: RegistrationStatusFailed, Description: "confirmed but credentials are missing"}, nil
		}
		return &RegistrationPoll{Status: RegistrationStatusConfirmed, ClientID: clientID, ClientSecret: clientSecret}, nil
	case "WAITING":
		return &RegistrationPoll{Status: RegistrationStatusWait}, nil
	case "EXPIRED":
		return &RegistrationPoll{Status: RegistrationStatusExpired}, nil
	default: // "FAIL" or anything unexpected
		return &RegistrationPoll{Status: RegistrationStatusFailed, Description: res.FailReason}, nil
	}
}
