package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// swapTelegramAPI points the validate handler at a fake Telegram API server.
// Restored automatically when the test ends.
func swapTelegramAPI(t *testing.T, url string) {
	t.Helper()
	old := telegramAPIBaseURL
	telegramAPIBaseURL = url
	t.Cleanup(func() { telegramAPIBaseURL = old })
}

// callValidateTelegram posts body to ValidateTelegramBotToken directly,
// mirroring the callRegistration helper used by the registration handlers.
func callValidateTelegram(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/im-channels/telegram/validate", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	NewIMHandler(nil).ValidateTelegramBotToken(c)
	out := map[string]any{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("response is not JSON: %v (%s)", err, w.Body.String())
		}
	}
	return w.Code, out
}

func TestValidateTelegramBotToken(t *testing.T) {
	const fakeToken = "123456:FAKE-TOKEN-FOR-TEST"

	fakeAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot"+fakeToken+"/getMe" {
			t.Errorf("unexpected getMe path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123,"is_bot":true,"first_name":"Test Bot","username":"test_bot"}}`))
	}))
	defer fakeAPI.Close()

	t.Run("valid token returns bot identity and never echoes the token", func(t *testing.T) {
		swapTelegramAPI(t, fakeAPI.URL)
		code, out := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%v", code, http.StatusOK, out)
		}
		data := dataOf(t, out)
		if data["valid"] != true {
			t.Fatalf("data.valid = %v, want true", data["valid"])
		}
		if data["username"] != "test_bot" {
			t.Fatalf("data.username = %v, want test_bot", data["username"])
		}
		if data["first_name"] != "Test Bot" {
			t.Fatalf("data.first_name = %v, want Test Bot", data["first_name"])
		}
		if !out["success"].(bool) {
			t.Fatalf("success = %v, want true", out["success"])
		}
		if strings.Contains(jsonString(t, out), fakeToken) {
			t.Fatalf("response echoes the token: %v", out)
		}
	})

	t.Run("invalid token returns 400 without echoing the token", func(t *testing.T) {
		invalidAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
		}))
		defer invalidAPI.Close()
		swapTelegramAPI(t, invalidAPI.URL)
		code, out := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body=%v", code, http.StatusBadRequest, out)
		}
		if !strings.Contains(jsonString(t, out), "invalid bot_token") {
			t.Fatalf("body = %v, want invalid bot_token error", out)
		}
		if strings.Contains(jsonString(t, out), fakeToken) {
			t.Fatalf("response echoes the token: %v", out)
		}
	})

	t.Run("empty token returns 400 without calling Telegram", func(t *testing.T) {
		hit := false
		guardAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit = true
			w.WriteHeader(http.StatusOK)
		}))
		defer guardAPI.Close()
		swapTelegramAPI(t, guardAPI.URL)
		for _, body := range []string{`{"bot_token":""}`, `{"bot_token":"   "}`, `{}`} {
			code, out := callValidateTelegram(t, body)
			if code != http.StatusBadRequest {
				t.Fatalf("body %s: status = %d, want %d; body=%v", body, code, http.StatusBadRequest, out)
			}
			if !strings.Contains(jsonString(t, out), "bot_token is required") {
				t.Fatalf("body %s: response = %v, want bot_token is required error", body, out)
			}
		}
		if hit {
			t.Fatal("empty token must not call the Telegram API")
		}
	})

	t.Run("telegram 5xx returns 502 not 400", func(t *testing.T) {
		errAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":500,"description":"Internal Server Error"}`))
		}))
		defer errAPI.Close()
		swapTelegramAPI(t, errAPI.URL)
		code, out := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d, want %d; body=%v", code, http.StatusBadGateway, out)
		}
		if !strings.Contains(jsonString(t, out), "failed to reach Telegram API") {
			t.Fatalf("body = %v, want failed to reach Telegram API error", out)
		}
	})

	t.Run("telegram 500 with unparseable body returns 502", func(t *testing.T) {
		errAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`not json`))
		}))
		defer errAPI.Close()
		swapTelegramAPI(t, errAPI.URL)
		code, _ := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d, want %d", code, http.StatusBadGateway)
		}
	})

	t.Run("telegram 403 keeps 400 invalid token", func(t *testing.T) {
		errAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":403,"description":"Forbidden"}`))
		}))
		defer errAPI.Close()
		swapTelegramAPI(t, errAPI.URL)
		code, out := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body=%v", code, http.StatusBadRequest, out)
		}
		if !strings.Contains(jsonString(t, out), "invalid bot_token") {
			t.Fatalf("body = %v, want invalid bot_token error", out)
		}
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		swapTelegramAPI(t, fakeAPI.URL)
		code, _ := callValidateTelegram(t, `not json`)
		if code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", code, http.StatusBadRequest)
		}
	})

	t.Run("unreachable Telegram API returns 502", func(t *testing.T) {
		swapTelegramAPI(t, "http://127.0.0.1:1")
		code, out := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d, want %d; body=%v", code, http.StatusBadGateway, out)
		}
	})

	t.Run("timeout returns 502", func(t *testing.T) {
		slowAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(500 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		}))
		defer slowAPI.Close()
		swapTelegramAPI(t, slowAPI.URL)
		oldClient := telegramValidateHTTPClient
		telegramValidateHTTPClient = &http.Client{Timeout: 50 * time.Millisecond}
		t.Cleanup(func() { telegramValidateHTTPClient = oldClient })
		code, _ := callValidateTelegram(t, `{"bot_token":"`+fakeToken+`"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d, want %d", code, http.StatusBadGateway)
		}
	})
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return string(b)
}

func TestCreateIMChannelRejectsTelegramWithoutBotToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/agents/:id/im-channels", NewIMHandler(nil).CreateIMChannel)

	for _, body := range []string{
		`{"platform":"telegram"}`,
		`{"platform":"telegram","credentials":{}}`,
		`{"platform":"telegram","credentials":{"bot_token":""}}`,
	} {
		req := httptest.NewRequest(
			http.MethodPost,
			"/agents/agent-1/im-channels",
			strings.NewReader(body),
		)
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), types.TenantIDContextKey, uint64(42)))
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, req)

		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want %d; body=%s", body, recorder.Code, http.StatusBadRequest, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), "bot_token is required") {
			t.Fatalf("body %s: body = %s, want bot_token is required error", body, recorder.Body.String())
		}
	}
}
