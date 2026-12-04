package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/im/dingtalk"
	"github.com/Tencent/WeKnora/internal/im/feishu"
	"github.com/gin-gonic/gin"
)

type fakeFeishuRegistrar struct {
	begin    *feishu.RegistrationBegin
	beginErr error
	poll     *feishu.RegistrationPoll
	pollErr  error
	gotCode  string
}

func (f *fakeFeishuRegistrar) Begin(context.Context) (*feishu.RegistrationBegin, error) {
	return f.begin, f.beginErr
}
func (f *fakeFeishuRegistrar) Poll(_ context.Context, code string) (*feishu.RegistrationPoll, error) {
	f.gotCode = code
	return f.poll, f.pollErr
}

type fakeDingtalkRegistrar struct {
	begin    *dingtalk.RegistrationBegin
	beginErr error
	poll     *dingtalk.RegistrationPoll
	pollErr  error
}

func (f *fakeDingtalkRegistrar) Begin(context.Context) (*dingtalk.RegistrationBegin, error) {
	return f.begin, f.beginErr
}
func (f *fakeDingtalkRegistrar) Poll(context.Context, string) (*dingtalk.RegistrationPoll, error) {
	return f.poll, f.pollErr
}

func swapRegistrars(t *testing.T, f feishuRegistrar, d dingtalkRegistrar) {
	t.Helper()
	oldF, oldD := feishuRegistration, dingtalkRegistration
	feishuRegistration, dingtalkRegistration = f, d
	t.Cleanup(func() { feishuRegistration, dingtalkRegistration = oldF, oldD })
}

func callRegistration(t *testing.T, fn gin.HandlerFunc, body string) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	fn(c)
	out := map[string]any{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("response is not JSON: %v (%s)", err, w.Body.String())
		}
	}
	return w.Code, out
}

func dataOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	d, ok := out["data"].(map[string]any)
	if !ok {
		t.Fatalf("response has no data object: %v", out)
	}
	return d
}

func TestFeishuRegistrationHandlers(t *testing.T) {
	h := &IMHandler{}

	t.Run("start returns qr_url and device_code", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{begin: &feishu.RegistrationBegin{QRURL: "https://open.feishu.cn/x", DeviceCode: "dev", Interval: 5, ExpiresIn: 600}}, nil)
		code, out := callRegistration(t, h.FeishuStartRegistration, "")
		if code != http.StatusOK {
			t.Fatalf("status = %d", code)
		}
		d := dataOf(t, out)
		if d["qr_url"] != "https://open.feishu.cn/x" || d["device_code"] != "dev" {
			t.Fatalf("data = %v", d)
		}
	})

	t.Run("start failure does not leak the upstream error", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{beginErr: errors.New("dial tcp 10.0.0.1: secret-internal-detail")}, nil)
		code, out := callRegistration(t, h.FeishuStartRegistration, "")
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
		if strings.Contains(out["error"].(string), "secret-internal-detail") {
			t.Fatalf("upstream error leaked: %v", out)
		}
	})

	t.Run("poll requires device_code", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{}, nil)
		code, _ := callRegistration(t, h.FeishuPollRegistration, `{}`)
		if code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll waiting carries no credentials", func(t *testing.T) {
		fake := &fakeFeishuRegistrar{poll: &feishu.RegistrationPoll{Status: feishu.RegistrationStatusWait, Interval: 10}}
		swapRegistrars(t, fake, nil)
		code, out := callRegistration(t, h.FeishuPollRegistration, `{"device_code":"dev-7"}`)
		if code != http.StatusOK || fake.gotCode != "dev-7" {
			t.Fatalf("status = %d, device_code = %q", code, fake.gotCode)
		}
		d := dataOf(t, out)
		if d["status"] != "wait" || d["credentials"] != nil || d["interval"] != float64(10) {
			t.Fatalf("data = %v", d)
		}
	})

	t.Run("poll confirmed returns app_id and app_secret", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{poll: &feishu.RegistrationPoll{Status: feishu.RegistrationStatusConfirmed, AppID: "cli_1", AppSecret: "sec_1"}}, nil)
		_, out := callRegistration(t, h.FeishuPollRegistration, `{"device_code":"d"}`)
		creds, _ := dataOf(t, out)["credentials"].(map[string]any)
		if creds["app_id"] != "cli_1" || creds["app_secret"] != "sec_1" {
			t.Fatalf("credentials = %v", creds)
		}
	})

	t.Run("lark tenant maps to 400 with a code", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{pollErr: feishu.ErrRegistrationLarkTenant}, nil)
		code, out := callRegistration(t, h.FeishuPollRegistration, `{"device_code":"d"}`)
		if code != http.StatusBadRequest || out["code"] != "lark_tenant" {
			t.Fatalf("status = %d, body = %v", code, out)
		}
	})

	t.Run("poll upstream failure is a 502", func(t *testing.T) {
		swapRegistrars(t, &fakeFeishuRegistrar{pollErr: errors.New("boom")}, nil)
		code, _ := callRegistration(t, h.FeishuPollRegistration, `{"device_code":"d"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})
}

func TestDingTalkRegistrationHandlers(t *testing.T) {
	h := &IMHandler{}

	t.Run("start returns qr_url and device_code", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{begin: &dingtalk.RegistrationBegin{QRURL: "https://open-dev.dingtalk.com/v", DeviceCode: "dev", Interval: 2, ExpiresIn: 7200}})
		code, out := callRegistration(t, h.DingTalkStartRegistration, "")
		d := dataOf(t, out)
		if code != http.StatusOK || d["qr_url"] != "https://open-dev.dingtalk.com/v" || d["device_code"] != "dev" {
			t.Fatalf("status = %d, data = %v", code, d)
		}
	})

	t.Run("start failure is a 502", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{beginErr: errors.New("boom")})
		code, _ := callRegistration(t, h.DingTalkStartRegistration, "")
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll requires device_code", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{})
		code, _ := callRegistration(t, h.DingTalkPollRegistration, `{}`)
		if code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll failed keeps the reason but no credentials", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{poll: &dingtalk.RegistrationPoll{Status: dingtalk.RegistrationStatusFailed, Description: "rejected"}})
		_, out := callRegistration(t, h.DingTalkPollRegistration, `{"device_code":"d"}`)
		d := dataOf(t, out)
		if d["status"] != "failed" || d["description"] != "rejected" || d["credentials"] != nil {
			t.Fatalf("data = %v", d)
		}
	})

	t.Run("poll confirmed returns client_id and client_secret", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{poll: &dingtalk.RegistrationPoll{Status: dingtalk.RegistrationStatusConfirmed, ClientID: "ding1", ClientSecret: "s1"}})
		_, out := callRegistration(t, h.DingTalkPollRegistration, `{"device_code":"d"}`)
		creds, _ := dataOf(t, out)["credentials"].(map[string]any)
		if creds["client_id"] != "ding1" || creds["client_secret"] != "s1" {
			t.Fatalf("credentials = %v", creds)
		}
	})

	t.Run("poll upstream failure is a 502", func(t *testing.T) {
		swapRegistrars(t, nil, &fakeDingtalkRegistrar{pollErr: errors.New("boom")})
		code, _ := callRegistration(t, h.DingTalkPollRegistration, `{"device_code":"d"}`)
		if code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})
}
