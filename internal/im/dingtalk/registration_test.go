package dingtalk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newRegistrationTestServer routes the three registration paths to handlers
// that receive the decoded JSON body and return (HTTP status, response body).
func newRegistrationTestServer(t *testing.T, routes map[string]func(body map[string]string) (int, string)) *RegistrationService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := routes[r.URL.Path]
		if !ok || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content type = %q", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		body := map[string]string{}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("bad JSON body %q: %v", raw, err)
		}
		status, resp := h(body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return NewRegistrationServiceWithClient(srv.Client(), srv.URL)
}

func TestRegistrationBegin(t *testing.T) {
	t.Run("init then begin", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/init": func(b map[string]string) (int, string) {
				if b["source"] != registrationSource {
					t.Errorf("source = %q", b["source"])
				}
				return 200, `{"errcode":0,"errmsg":"ok","nonce":"n-1","expires_in":300}`
			},
			"/app/registration/begin": func(b map[string]string) (int, string) {
				if b["nonce"] != "n-1" {
					t.Errorf("nonce = %q", b["nonce"])
				}
				return 200, `{"errcode":0,"errmsg":"ok","device_code":"dev-9","verification_uri_complete":"https://open-dev.dingtalk.com/verify?code=abc","expires_in":7200,"interval":2}`
			},
		})
		got, err := svc.Begin(context.Background())
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		if got.DeviceCode != "dev-9" || got.QRURL != "https://open-dev.dingtalk.com/verify?code=abc" || got.Interval != 2 || got.ExpiresIn != 7200 {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("interval is clamped and defaults applied", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/init": func(map[string]string) (int, string) { return 200, `{"errcode":0,"nonce":"n"}` },
			"/app/registration/begin": func(map[string]string) (int, string) {
				return 200, `{"errcode":0,"device_code":"d","verification_uri_complete":"https://x/y","interval":1}`
			},
		})
		got, err := svc.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Interval != registrationMinInterval || got.ExpiresIn != registrationDefaultExpireIn {
			t.Fatalf("got %+v", got)
		}
	})

	t.Run("api errcode is an error", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/init": func(map[string]string) (int, string) { return 200, `{"errcode":40035,"errmsg":"bad source"}` },
		})
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("missing nonce", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/init": func(map[string]string) (int, string) { return 200, `{"errcode":0}` },
		})
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("missing device code", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/init":  func(map[string]string) (int, string) { return 200, `{"errcode":0,"nonce":"n"}` },
			"/app/registration/begin": func(map[string]string) (int, string) { return 200, `{"errcode":0}` },
		})
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRegistrationPoll(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus string
		wantID     string
		wantSecret string
		wantDesc   string
	}{
		{name: "waiting", body: `{"errcode":0,"status":"WAITING"}`, wantStatus: RegistrationStatusWait},
		{name: "lower-case status is tolerated", body: `{"errcode":0,"status":"waiting"}`, wantStatus: RegistrationStatusWait},
		{name: "expired", body: `{"errcode":0,"status":"EXPIRED"}`, wantStatus: RegistrationStatusExpired},
		{name: "fail with reason", body: `{"errcode":0,"status":"FAIL","fail_reason":"user rejected"}`, wantStatus: RegistrationStatusFailed, wantDesc: "user rejected"},
		{name: "unknown status fails closed", body: `{"errcode":0,"status":"WEIRD"}`, wantStatus: RegistrationStatusFailed},
		{
			name: "success", body: `{"errcode":0,"status":"SUCCESS","client_id":"dingabc","client_secret":"s3cret"}`,
			wantStatus: RegistrationStatusConfirmed, wantID: "dingabc", wantSecret: "s3cret",
		},
		{name: "success without credentials is a failure", body: `{"errcode":0,"status":"SUCCESS"}`, wantStatus: RegistrationStatusFailed, wantDesc: "confirmed but credentials are missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
				"/app/registration/poll": func(b map[string]string) (int, string) {
					if b["device_code"] != "dev-1" {
						t.Errorf("device_code = %q", b["device_code"])
					}
					return 200, tc.body
				},
			})
			got, err := svc.Poll(context.Background(), "dev-1")
			if err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if got.Status != tc.wantStatus || got.ClientID != tc.wantID || got.ClientSecret != tc.wantSecret || got.Description != tc.wantDesc {
				t.Fatalf("got %+v", got)
			}
		})
	}

	t.Run("api errcode is an error", func(t *testing.T) {
		svc := newRegistrationTestServer(t, map[string]func(map[string]string) (int, string){
			"/app/registration/poll": func(map[string]string) (int, string) { return 200, `{"errcode":853001,"errmsg":"invalid device_code"}` },
		})
		if _, err := svc.Poll(context.Background(), "dev-1"); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("blank device code is rejected before any request", func(t *testing.T) {
		svc := NewRegistrationServiceWithClient(http.DefaultClient, "http://127.0.0.1:1")
		if _, err := svc.Poll(context.Background(), ""); err == nil {
			t.Fatal("expected error")
		}
	})
}
