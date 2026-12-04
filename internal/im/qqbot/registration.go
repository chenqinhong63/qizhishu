package qqbot

// Scan-to-create-bot registration for the QQ bot platform (q.qq.com). Two POST
// calls, exposed as two stateless steps so an HTTP API can drive them from a
// browser:
//
//	Begin → POST /lite/create_bind_task  {"key": <base64 AES-256 key>} → task_id
//	Poll  → POST /lite/poll_bind_result  {"task_id"}                   → status, and
//	        bot_appid / bot_encrypt_secret once the user confirmed
//
// The AppSecret is returned AES-256-GCM encrypted with a key generated here, so
// it never crosses the wire in plaintext. Layout of the ciphertext after
// base64-decoding: IV (12 bytes) | ciphertext | GCM tag (16 bytes).
//
// Statelessness: the device code handed to the browser is "<task_id>:<key>".
// The key only decrypts a secret that this same admin session receives anyway.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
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
	// DefaultRegistrationBaseURL is the QQ open platform host that serves the flow.
	DefaultRegistrationBaseURL = "https://q.qq.com"

	// registrationConnectURL is the official page the QR code points to.
	registrationConnectURL = "https://q.qq.com/qqbot/openclaw/connect.html"

	registrationInterval       = 3
	registrationExpiresIn      = 600
	registrationRequestTimeout = 15 * time.Second
	registrationKeyBytes       = 32
	gcmNonceBytes              = 12

	// Poll statuses returned to callers (same vocabulary as the other flows).
	RegistrationStatusWait      = "wait"
	RegistrationStatusConfirmed = "confirmed"
	RegistrationStatusExpired   = "expired"
	RegistrationStatusFailed    = "failed"

	// Values of "status" in poll_bind_result.
	bindStatusPending   = 1
	bindStatusCompleted = 2
	bindStatusExpired   = 3
)

var taskIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ErrInvalidDeviceCode means the device code is malformed; it is a client error.
var ErrInvalidDeviceCode = errors.New("invalid device_code")

// RegistrationBegin is the result of starting a registration.
type RegistrationBegin struct {
	// QRURL is the text to render as a QR code (also openable as a link).
	QRURL string `json:"qr_url"`
	// DeviceCode is the opaque value used to poll ("<task_id>:<key>").
	DeviceCode string `json:"device_code"`
	// Interval is the recommended poll interval in seconds.
	Interval int `json:"interval"`
	// ExpiresIn is the local waiting limit in seconds (QQ does not report one).
	ExpiresIn int `json:"expires_in"`
}

// RegistrationPoll is the result of one poll.
type RegistrationPoll struct {
	Status       string `json:"status"`
	AppID        string `json:"app_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	Description  string `json:"description,omitempty"`
}

// RegistrationService drives the QQ scan-to-create-bot flow.
type RegistrationService struct {
	client  *http.Client
	baseURL string
}

// NewRegistrationService returns a service that talks to the real QQ host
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
	RetCode json.Number `json:"retcode"`
	Msg     string      `json:"msg"`
	Data    struct {
		TaskID           string `json:"task_id"`
		Status           int    `json:"status"`
		BotAppID         string `json:"bot_appid"`
		BotEncryptSecret string `json:"bot_encrypt_secret"`
	} `json:"data"`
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
		return nil, fmt.Errorf("request qq registration: %w", err)
	}
	defer resp.Body.Close()

	body, err := im.ReadIMResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	var out registrationResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode qq registration response (HTTP %d): %w", resp.StatusCode, err)
	}
	if code := out.RetCode.String(); code != "" && code != "0" {
		return nil, fmt.Errorf("qq registration %s: %s (retcode=%s)", path, out.Msg, code)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qq registration %s returned HTTP %d", path, resp.StatusCode)
	}
	return &out, nil
}

// Begin starts a registration and returns the QR URL to show to the user.
func (s *RegistrationService) Begin(ctx context.Context) (*RegistrationBegin, error) {
	rawKey := make([]byte, registrationKeyBytes)
	if _, err := rand.Read(rawKey); err != nil {
		return nil, fmt.Errorf("generate bind key: %w", err)
	}
	key := base64.StdEncoding.EncodeToString(rawKey)

	res, err := s.post(ctx, "/lite/create_bind_task", map[string]string{"key": key})
	if err != nil {
		return nil, err
	}
	taskID := strings.TrimSpace(res.Data.TaskID)
	if !taskIDPattern.MatchString(taskID) {
		return nil, errors.New("qq registration create_bind_task: response is missing a valid task_id")
	}
	return &RegistrationBegin{
		QRURL:      registrationConnectURL + "?task_id=" + url.QueryEscape(taskID),
		DeviceCode: taskID + ":" + key,
		Interval:   registrationInterval,
		ExpiresIn:  registrationExpiresIn,
	}, nil
}

func splitDeviceCode(deviceCode string) (taskID string, key []byte, err error) {
	taskID, keyB64, ok := strings.Cut(strings.TrimSpace(deviceCode), ":")
	if !ok || !taskIDPattern.MatchString(taskID) {
		return "", nil, ErrInvalidDeviceCode
	}
	key, err = base64.StdEncoding.DecodeString(keyB64)
	if err != nil || len(key) != registrationKeyBytes {
		return "", nil, ErrInvalidDeviceCode
	}
	return taskID, key, nil
}

// decryptSecret opens "IV(12) | ciphertext | tag(16)" with AES-256-GCM.
func decryptSecret(encryptedB64 string, key []byte) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encryptedB64))
	if err != nil {
		return "", fmt.Errorf("decode secret: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcmNonceBytes+gcm.Overhead() {
		return "", errors.New("encrypted secret is too short")
	}
	plain, err := gcm.Open(nil, raw[:gcmNonceBytes], raw[gcmNonceBytes:], nil)
	if err != nil {
		return "", errors.New("failed to decrypt secret")
	}
	return string(plain), nil
}

// Poll asks QQ once whether the user has confirmed.
func (s *RegistrationService) Poll(ctx context.Context, deviceCode string) (*RegistrationPoll, error) {
	taskID, key, err := splitDeviceCode(deviceCode)
	if err != nil {
		return nil, err
	}
	res, err := s.post(ctx, "/lite/poll_bind_result", map[string]string{"task_id": taskID})
	if err != nil {
		return nil, err
	}

	switch {
	case res.Data.Status == bindStatusCompleted:
		appID := strings.TrimSpace(res.Data.BotAppID)
		if appID == "" || appID == "0" || strings.TrimSpace(res.Data.BotEncryptSecret) == "" {
			return &RegistrationPoll{Status: RegistrationStatusFailed, Description: "confirmed but credentials are missing"}, nil
		}
		secret, err := decryptSecret(res.Data.BotEncryptSecret, key)
		if err != nil || strings.TrimSpace(secret) == "" {
			return &RegistrationPoll{Status: RegistrationStatusFailed, Description: "could not decrypt the bot secret"}, nil
		}
		return &RegistrationPoll{Status: RegistrationStatusConfirmed, AppID: appID, ClientSecret: strings.TrimSpace(secret)}, nil
	case res.Data.Status == bindStatusExpired:
		return &RegistrationPoll{Status: RegistrationStatusExpired}, nil
	case res.Data.Status <= bindStatusPending:
		return &RegistrationPoll{Status: RegistrationStatusWait}, nil
	default:
		return &RegistrationPoll{Status: RegistrationStatusFailed}, nil
	}
}
