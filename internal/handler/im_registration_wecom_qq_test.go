package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/im/qqbot"
	"github.com/Tencent/WeKnora/internal/im/wecom"
)

type fakeWecomRegistrar struct {
	begin    *wecom.RegistrationBegin
	beginErr error
	poll     *wecom.RegistrationPoll
	pollErr  error
}

func (f *fakeWecomRegistrar) Begin(context.Context) (*wecom.RegistrationBegin, error) {
	return f.begin, f.beginErr
}
func (f *fakeWecomRegistrar) Poll(context.Context, string) (*wecom.RegistrationPoll, error) {
	return f.poll, f.pollErr
}

type fakeQQBotRegistrar struct {
	begin    *qqbot.RegistrationBegin
	beginErr error
	poll     *qqbot.RegistrationPoll
	pollErr  error
}

func (f *fakeQQBotRegistrar) Begin(context.Context) (*qqbot.RegistrationBegin, error) {
	return f.begin, f.beginErr
}
func (f *fakeQQBotRegistrar) Poll(context.Context, string) (*qqbot.RegistrationPoll, error) {
	return f.poll, f.pollErr
}

func swapWecomQQRegistrars(t *testing.T, w wecomRegistrar, q qqbotRegistrar) {
	t.Helper()
	oldW, oldQ := wecomRegistration, qqbotRegistration
	wecomRegistration, qqbotRegistration = w, q
	t.Cleanup(func() { wecomRegistration, qqbotRegistration = oldW, oldQ })
}

func TestWeComRegistrationHandlers(t *testing.T) {
	h := &IMHandler{}

	t.Run("start returns qr_url and device_code", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{begin: &wecom.RegistrationBegin{QRURL: "https://work.weixin.qq.com/x", DeviceCode: "sc", Interval: 3, ExpiresIn: 300}}, nil)
		code, out := callRegistration(t, h.WeComStartRegistration, "")
		d := dataOf(t, out)
		if code != http.StatusOK || d["qr_url"] != "https://work.weixin.qq.com/x" || d["device_code"] != "sc" {
			t.Fatalf("status = %d, data = %v", code, d)
		}
	})

	t.Run("start failure does not leak the upstream error", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{beginErr: errors.New("dial tcp 10.0.0.1: secret-internal-detail")}, nil)
		code, out := callRegistration(t, h.WeComStartRegistration, "")
		if code != http.StatusBadGateway || out["error"] == nil || strings.Contains(out["error"].(string), "10.0.0.1") {
			t.Fatalf("status = %d, body = %v", code, out)
		}
	})

	t.Run("poll requires device_code", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{}, nil)
		if code, _ := callRegistration(t, h.WeComPollRegistration, `{}`); code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("malformed device_code is a 400", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{pollErr: wecom.ErrInvalidDeviceCode}, nil)
		if code, _ := callRegistration(t, h.WeComPollRegistration, `{"device_code":"a b"}`); code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll waiting and scanned carry no credentials", func(t *testing.T) {
		for _, st := range []string{wecom.RegistrationStatusWait, wecom.RegistrationStatusScanned} {
			swapWecomQQRegistrars(t, &fakeWecomRegistrar{poll: &wecom.RegistrationPoll{Status: st}}, nil)
			_, out := callRegistration(t, h.WeComPollRegistration, `{"device_code":"d"}`)
			d := dataOf(t, out)
			if d["status"] != st || d["credentials"] != nil {
				t.Fatalf("%s: data = %v", st, d)
			}
		}
	})

	t.Run("poll confirmed returns bot_id and bot_secret", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{poll: &wecom.RegistrationPoll{Status: wecom.RegistrationStatusConfirmed, BotID: "b1", BotSecret: "s1"}}, nil)
		_, out := callRegistration(t, h.WeComPollRegistration, `{"device_code":"d"}`)
		creds, _ := dataOf(t, out)["credentials"].(map[string]any)
		if creds["bot_id"] != "b1" || creds["bot_secret"] != "s1" {
			t.Fatalf("credentials = %v", creds)
		}
	})

	t.Run("poll upstream failure is a 502", func(t *testing.T) {
		swapWecomQQRegistrars(t, &fakeWecomRegistrar{pollErr: errors.New("boom")}, nil)
		if code, _ := callRegistration(t, h.WeComPollRegistration, `{"device_code":"d"}`); code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})
}

func TestQQBotRegistrationHandlers(t *testing.T) {
	h := &IMHandler{}

	t.Run("start returns qr_url and device_code", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{begin: &qqbot.RegistrationBegin{QRURL: "https://q.qq.com/c?task_id=t", DeviceCode: "t:k", Interval: 3, ExpiresIn: 600}})
		code, out := callRegistration(t, h.QQBotStartRegistration, "")
		d := dataOf(t, out)
		if code != http.StatusOK || d["qr_url"] != "https://q.qq.com/c?task_id=t" || d["device_code"] != "t:k" {
			t.Fatalf("status = %d, data = %v", code, d)
		}
	})

	t.Run("start failure is a 502", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{beginErr: errors.New("boom")})
		if code, _ := callRegistration(t, h.QQBotStartRegistration, ""); code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll requires device_code", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{})
		if code, _ := callRegistration(t, h.QQBotPollRegistration, `{}`); code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("malformed device_code is a 400", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{pollErr: qqbot.ErrInvalidDeviceCode})
		if code, _ := callRegistration(t, h.QQBotPollRegistration, `{"device_code":"x"}`); code != http.StatusBadRequest {
			t.Fatalf("status = %d", code)
		}
	})

	t.Run("poll failed keeps the reason but no credentials", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{poll: &qqbot.RegistrationPoll{Status: qqbot.RegistrationStatusFailed, Description: "nope"}})
		_, out := callRegistration(t, h.QQBotPollRegistration, `{"device_code":"d"}`)
		d := dataOf(t, out)
		if d["status"] != "failed" || d["description"] != "nope" || d["credentials"] != nil {
			t.Fatalf("data = %v", d)
		}
	})

	t.Run("poll confirmed returns app_id and client_secret", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{poll: &qqbot.RegistrationPoll{Status: qqbot.RegistrationStatusConfirmed, AppID: "1024", ClientSecret: "s1"}})
		_, out := callRegistration(t, h.QQBotPollRegistration, `{"device_code":"d"}`)
		creds, _ := dataOf(t, out)["credentials"].(map[string]any)
		if creds["app_id"] != "1024" || creds["client_secret"] != "s1" {
			t.Fatalf("credentials = %v", creds)
		}
	})

	t.Run("poll upstream failure is a 502", func(t *testing.T) {
		swapWecomQQRegistrars(t, nil, &fakeQQBotRegistrar{pollErr: errors.New("boom")})
		if code, _ := callRegistration(t, h.QQBotPollRegistration, `{"device_code":"d"}`); code != http.StatusBadGateway {
			t.Fatalf("status = %d", code)
		}
	})
}
