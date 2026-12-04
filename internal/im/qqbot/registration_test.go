package qqbot

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newRegistrationTestService(t *testing.T, h func(path string, body map[string]string) (int, string)) *RegistrationService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request %s (%s)", r.Method, r.Header.Get("Content-Type"))
		}
		raw, _ := io.ReadAll(r.Body)
		body := map[string]string{}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("bad JSON body %q: %v", raw, err)
		}
		status, resp := h(r.URL.Path, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return NewRegistrationServiceWithClient(srv.Client(), srv.URL)
}

// encryptForTest mirrors the platform: IV(12) | ciphertext | tag(16), base64.
func encryptForTest(t *testing.T, key []byte, plain string) string {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	iv := make([]byte, gcmNonceBytes)
	if _, err := rand.Read(iv); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(append(iv, gcm.Seal(nil, iv, []byte(plain), nil)...))
}

func TestRegistrationBegin(t *testing.T) {
	t.Run("creates task with a fresh key and returns qr url", func(t *testing.T) {
		var sentKey string
		svc := newRegistrationTestService(t, func(path string, body map[string]string) (int, string) {
			if path != "/lite/create_bind_task" {
				t.Errorf("path = %s", path)
			}
			sentKey = body["key"]
			return 200, `{"retcode":0,"msg":"success","data":{"task_id":"901a8250-9e41-4fe8-bf58-7344c258b8b7"}}`
		})
		got, err := svc.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if raw, err := base64.StdEncoding.DecodeString(sentKey); err != nil || len(raw) != registrationKeyBytes {
			t.Fatalf("key sent upstream is not a 32-byte base64 key: %q (%v)", sentKey, err)
		}
		wantURL := registrationConnectURL + "?task_id=901a8250-9e41-4fe8-bf58-7344c258b8b7"
		if got.QRURL != wantURL {
			t.Fatalf("qr url = %q", got.QRURL)
		}
		if got.DeviceCode != "901a8250-9e41-4fe8-bf58-7344c258b8b7:"+sentKey {
			t.Fatalf("device code = %q", got.DeviceCode)
		}
		// Two flows never share a key.
		svc2 := newRegistrationTestService(t, func(_ string, body map[string]string) (int, string) {
			if body["key"] == sentKey {
				t.Error("key was reused across flows")
			}
			return 200, `{"retcode":0,"data":{"task_id":"t2"}}`
		})
		if _, err := svc2.Begin(context.Background()); err != nil {
			t.Fatal(err)
		}
	})

	for name, body := range map[string]string{
		"retcode":         `{"retcode":10001,"msg":"nope"}`,
		"missing task id": `{"retcode":0,"data":{}}`,
		"odd task id":     `{"retcode":0,"data":{"task_id":"a&b"}}`,
		"not json":        `<html>`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) { return 200, body })
			if _, err := svc.Begin(context.Background()); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestRegistrationPoll(t *testing.T) {
	key := make([]byte, registrationKeyBytes)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	code := "task-1:" + base64.StdEncoding.EncodeToString(key)

	poll := func(t *testing.T, data string) *RegistrationPoll {
		t.Helper()
		svc := newRegistrationTestService(t, func(path string, body map[string]string) (int, string) {
			if path != "/lite/poll_bind_result" || body["task_id"] != "task-1" {
				t.Errorf("unexpected request %s %v", path, body)
			}
			if _, leaked := body["key"]; leaked {
				t.Error("the key must not be sent when polling")
			}
			return 200, `{"retcode":0,"msg":"success","data":` + data + `}`
		})
		got, err := svc.Poll(context.Background(), code)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("waiting", func(t *testing.T) {
		for _, st := range []int{0, 1} {
			if got := poll(t, fmt.Sprintf(`{"status":%d,"bot_appid":"0","bot_encrypt_secret":""}`, st)); got.Status != RegistrationStatusWait {
				t.Errorf("status %d -> %+v", st, got)
			}
		}
	})
	t.Run("expired", func(t *testing.T) {
		if got := poll(t, `{"status":3}`); got.Status != RegistrationStatusExpired {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("unknown status", func(t *testing.T) {
		if got := poll(t, `{"status":9}`); got.Status != RegistrationStatusFailed {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("completed decrypts the secret", func(t *testing.T) {
		enc := encryptForTest(t, key, "my-app-secret")
		got := poll(t, fmt.Sprintf(`{"status":2,"bot_appid":"1024","bot_encrypt_secret":%q}`, enc))
		if got.Status != RegistrationStatusConfirmed || got.AppID != "1024" || got.ClientSecret != "my-app-secret" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("completed with the wrong key fails closed", func(t *testing.T) {
		other := make([]byte, registrationKeyBytes)
		_, _ = rand.Read(other)
		enc := encryptForTest(t, other, "my-app-secret")
		got := poll(t, fmt.Sprintf(`{"status":2,"bot_appid":"1024","bot_encrypt_secret":%q}`, enc))
		if got.Status != RegistrationStatusFailed || got.ClientSecret != "" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("completed with tampered ciphertext fails closed", func(t *testing.T) {
		raw, _ := base64.StdEncoding.DecodeString(encryptForTest(t, key, "my-app-secret"))
		raw[len(raw)-1] ^= 0xff
		got := poll(t, fmt.Sprintf(`{"status":2,"bot_appid":"1024","bot_encrypt_secret":%q}`, base64.StdEncoding.EncodeToString(raw)))
		if got.Status != RegistrationStatusFailed {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("completed without credentials", func(t *testing.T) {
		if got := poll(t, `{"status":2,"bot_appid":"0","bot_encrypt_secret":""}`); got.Status != RegistrationStatusFailed {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("malformed device codes never reach upstream", func(t *testing.T) {
		svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) {
			t.Error("must not call upstream")
			return 200, `{}`
		})
		shortKey := base64.StdEncoding.EncodeToString([]byte("short"))
		for _, bad := range []string{"", "task-1", "task-1:", "task-1:!!!", "task-1:" + shortKey, "a b:" + base64.StdEncoding.EncodeToString(key), ":" + base64.StdEncoding.EncodeToString(key), strings.Repeat("a", 200) + ":x"} {
			if _, err := svc.Poll(context.Background(), bad); err == nil {
				t.Errorf("code %q: expected error", bad)
			}
		}
	})
}
