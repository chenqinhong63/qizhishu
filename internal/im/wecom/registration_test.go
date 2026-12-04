package wecom

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newRegistrationTestService(t *testing.T, h func(path string, q map[string]string) (int, string)) *RegistrationService {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		q := map[string]string{}
		for k, v := range r.URL.Query() {
			q[k] = v[0]
		}
		status, body := h(r.URL.Path, q)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewRegistrationServiceWithClient(srv.Client(), srv.URL)
}

func TestRegistrationBegin(t *testing.T) {
	t.Run("returns auth url and scode", func(t *testing.T) {
		svc := newRegistrationTestService(t, func(path string, q map[string]string) (int, string) {
			if path != "/ai/qc/generate" || q["source"] != registrationSource || q["plat"] != registrationPlatform {
				t.Errorf("unexpected request %s %v", path, q)
			}
			return 200, `{"data":{"scode":"abc_123-X","auth_url":"https://work.weixin.qq.com/ai/qc/c?s=abc_123-X&for_native=true"}}`
		})
		got, err := svc.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.DeviceCode != "abc_123-X" || !strings.HasPrefix(got.QRURL, "https://work.weixin.qq.com/") || got.Interval <= 0 || got.ExpiresIn <= 0 {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	for name, body := range map[string]string{
		"missing scode":      `{"data":{"auth_url":"https://work.weixin.qq.com/x"}}`,
		"missing auth url":   `{"data":{"scode":"abc"}}`,
		"scode with symbols": `{"data":{"scode":"a&b=c","auth_url":"https://work.weixin.qq.com/x"}}`,
		"non-https auth url": `{"data":{"scode":"abc","auth_url":"javascript:alert(1)"}}`,
		"errcode":            `{"errcode":40001,"errmsg":"boom"}`,
		"not json":           `<html>`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) { return 200, body })
			if _, err := svc.Begin(context.Background()); err == nil {
				t.Fatal("expected error")
			}
		})
	}

	t.Run("http error", func(t *testing.T) {
		svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) { return 500, `{}` })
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
	}{
		{"pending", `{"data":{"status":"pending"}}`, RegistrationStatusWait, "", ""},
		{"no status", `{"data":{}}`, RegistrationStatusWait, "", ""},
		{"scanned", `{"data":{"status":"scaned"}}`, RegistrationStatusScanned, "", ""},
		{"expired", `{"data":{"status":"expired"}}`, RegistrationStatusExpired, "", ""},
		{"success", `{"data":{"status":"success","bot_info":{"botid":" b1 ","secret":" s1 "}}}`, RegistrationStatusConfirmed, "b1", "s1"},
		{"success without credentials", `{"data":{"status":"success"}}`, RegistrationStatusFailed, "", ""},
		{"just generated", `{"data":{"status":"init"}}`, RegistrationStatusWait, "", ""},
		{"unknown status keeps waiting", `{"data":{"status":"weird"}}`, RegistrationStatusWait, "", ""},
		{"explicit failure", `{"data":{"status":"fail"}}`, RegistrationStatusFailed, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newRegistrationTestService(t, func(path string, q map[string]string) (int, string) {
				if path != "/ai/qc/query_result" || q["scode"] != "code-1" {
					t.Errorf("unexpected request %s %v", path, q)
				}
				return 200, tc.body
			})
			got, err := svc.Poll(context.Background(), "code-1")
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.wantStatus || got.BotID != tc.wantID || got.BotSecret != tc.wantSecret {
				t.Fatalf("got %+v", got)
			}
		})
	}

	t.Run("rejects malformed device code without calling out", func(t *testing.T) {
		svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) {
			t.Error("must not call upstream")
			return 200, `{}`
		})
		for _, code := range []string{"", "  ", "a&scode=b", "a b", strings.Repeat("a", 200)} {
			if _, err := svc.Poll(context.Background(), code); err == nil {
				t.Errorf("code %q: expected error", code)
			}
		}
	})

	t.Run("upstream error", func(t *testing.T) {
		svc := newRegistrationTestService(t, func(string, map[string]string) (int, string) { return 502, `bad gateway` })
		if _, err := svc.Poll(context.Background(), "code-1"); err == nil {
			t.Fatal("expected error")
		}
	})
}
