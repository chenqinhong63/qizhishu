package feishu

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// newRegistrationTestServer serves the registration endpoint. handler receives
// the parsed form and returns (status, body).
func newRegistrationTestServer(t *testing.T, handler func(form url.Values) (int, string)) *RegistrationService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != registrationEndpoint {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
			t.Errorf("content type = %q", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		form, err := url.ParseQuery(string(raw))
		if err != nil {
			t.Errorf("bad form: %v", err)
		}
		status, body := handler(form)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewRegistrationServiceWithClient(srv.Client(), srv.URL)
}

func TestRegistrationBeginBuildsQRURL(t *testing.T) {
	svc := newRegistrationTestServer(t, func(form url.Values) (int, string) {
		want := map[string]string{
			"action":            "begin",
			"archetype":         "PersonalAgent",
			"auth_method":       "client_secret",
			"request_user_info": "open_id",
		}
		for k, v := range want {
			if form.Get(k) != v {
				t.Errorf("form[%s] = %q, want %q", k, form.Get(k), v)
			}
		}
		return 200, `{"device_code":"dev-123","user_code":"ABCD","verification_uri_complete":"https://open.feishu.cn/page/cli?user_code=ABCD","expire_in":300,"interval":7}`
	})

	got, err := svc.Begin(context.Background())
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if got.DeviceCode != "dev-123" || got.Interval != 7 || got.ExpiresIn != 300 {
		t.Fatalf("unexpected begin result: %+v", got)
	}

	u, err := url.Parse(got.QRURL)
	if err != nil {
		t.Fatalf("QRURL not parseable: %v", err)
	}
	q := u.Query()
	if u.Host != "open.feishu.cn" || q.Get("user_code") != "ABCD" {
		t.Errorf("verification URL was not preserved: %s", got.QRURL)
	}
	if q.Get("name") != registrationAppName || q.Get("desc") != registrationAppDesc {
		t.Errorf("app preset missing: name=%q desc=%q", q.Get("name"), q.Get("desc"))
	}
	if q.Get("source") != registrationSource || q.Get("from") != "sdk" || q.Get("tp") != "sdk" {
		t.Errorf("source params missing: %v", q)
	}

	// The addons blob must round-trip to the scopes/events the adapter needs.
	zr, err := gzip.NewReader(bytes.NewReader(mustDecodeAddons(t, q.Get("addons"))))
	if err != nil {
		t.Fatalf("addons is not gzip: %v", err)
	}
	raw, _ := io.ReadAll(zr)
	var addons struct {
		Scopes struct {
			Tenant []string `json:"tenant"`
		} `json:"scopes"`
		Events struct {
			Items struct {
				Tenant []string `json:"tenant"`
			} `json:"items"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &addons); err != nil {
		t.Fatalf("addons JSON: %v", err)
	}
	if len(addons.Events.Items.Tenant) != 1 || addons.Events.Items.Tenant[0] != "im.message.receive_v1" {
		t.Errorf("events = %v", addons.Events.Items.Tenant)
	}
	hasScope := func(s string) bool {
		for _, v := range addons.Scopes.Tenant {
			if v == s {
				return true
			}
		}
		return false
	}
	for _, s := range []string{"im:message:send_as_bot", "im:resource", "cardkit:card:write"} {
		if !hasScope(s) {
			t.Errorf("scope %q missing from %v", s, addons.Scopes.Tenant)
		}
	}
}

func mustDecodeAddons(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("addons is not base64url: %v", err)
	}
	return b
}

func TestRegistrationBeginDefaultsAndErrors(t *testing.T) {
	t.Run("defaults when interval and expiry are absent", func(t *testing.T) {
		svc := newRegistrationTestServer(t, func(url.Values) (int, string) {
			return 200, `{"device_code":"d","verification_uri_complete":"https://open.feishu.cn/x"}`
		})
		got, err := svc.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Interval != registrationDefaultInterval || got.ExpiresIn != registrationDefaultExpireIn {
			t.Fatalf("defaults not applied: %+v", got)
		}
	})
	t.Run("expires_in is accepted as an alias", func(t *testing.T) {
		svc := newRegistrationTestServer(t, func(url.Values) (int, string) {
			return 200, `{"device_code":"d","verification_uri_complete":"https://open.feishu.cn/x","expires_in":120}`
		})
		got, err := svc.Begin(context.Background())
		if err != nil || got.ExpiresIn != 120 {
			t.Fatalf("got %+v, err %v", got, err)
		}
	})
	t.Run("error body", func(t *testing.T) {
		svc := newRegistrationTestServer(t, func(url.Values) (int, string) {
			return 400, `{"error":"invalid_request","error_description":"nope"}`
		})
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("missing device code", func(t *testing.T) {
		svc := newRegistrationTestServer(t, func(url.Values) (int, string) { return 200, `{}` })
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})
	t.Run("non-JSON body", func(t *testing.T) {
		svc := newRegistrationTestServer(t, func(url.Values) (int, string) { return 502, `<html>bad gateway</html>` })
		if _, err := svc.Begin(context.Background()); err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestRegistrationPoll(t *testing.T) {
	cases := []struct {
		name         string
		status       int
		body         string
		wantStatus   string
		wantID       string
		wantSecret   string
		wantInterval int
		wantErr      error
	}{
		{name: "pending is HTTP 400", status: 400, body: `{"error":"authorization_pending"}`, wantStatus: RegistrationStatusWait},
		{name: "empty error keeps waiting", status: 200, body: `{}`, wantStatus: RegistrationStatusWait},
		{name: "slow_down widens interval", status: 400, body: `{"error":"slow_down"}`, wantStatus: RegistrationStatusWait, wantInterval: registrationDefaultInterval + 5},
		{name: "expired", status: 400, body: `{"error":"expired_token"}`, wantStatus: RegistrationStatusExpired},
		{name: "denied", status: 400, body: `{"error":"access_denied"}`, wantStatus: RegistrationStatusDenied},
		{name: "unknown error", status: 400, body: `{"error":"boom","error_description":"why"}`, wantStatus: RegistrationStatusFailed},
		{
			name: "confirmed", status: 200,
			body:       `{"client_id":"cli_a1","client_secret":"sec_b2","user_info":{"open_id":"ou_1","tenant_brand":"feishu"}}`,
			wantStatus: RegistrationStatusConfirmed, wantID: "cli_a1", wantSecret: "sec_b2",
		},
		{
			name: "lark tenant is rejected", status: 200,
			body:    `{"client_id":"cli_a1","client_secret":"sec_b2","user_info":{"tenant_brand":"lark"}}`,
			wantErr: ErrRegistrationLarkTenant,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newRegistrationTestServer(t, func(form url.Values) (int, string) {
				if form.Get("action") != "poll" || form.Get("device_code") != "dev-1" {
					t.Errorf("unexpected poll form: %v", form)
				}
				return tc.status, tc.body
			})
			got, err := svc.Poll(context.Background(), "dev-1")
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Poll: %v", err)
			}
			if got.Status != tc.wantStatus || got.AppID != tc.wantID || got.AppSecret != tc.wantSecret || got.Interval != tc.wantInterval {
				t.Fatalf("got %+v", got)
			}
		})
	}

	t.Run("blank device code is rejected before any request", func(t *testing.T) {
		svc := NewRegistrationServiceWithClient(http.DefaultClient, "http://127.0.0.1:1")
		if _, err := svc.Poll(context.Background(), "  "); err == nil {
			t.Fatal("expected error")
		}
	})
}
