package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// stubEmailUserService is a UserService whose only implemented method
// is GetUserByEmail; everything else panics via the embedded nil
// interface. It lets the verification tests control whether an email
// counts as already registered.
type stubEmailUserService struct {
	interfaces.UserService
	byEmail map[string]*types.User
}

func (s *stubEmailUserService) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	if u, ok := s.byEmail[email]; ok {
		return u, nil
	}
	return nil, nil
}

func newTestEmailVerificationService(t *testing.T) (*EmailVerificationService, *miniredis.Miniredis, *[]string) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	sent := []string{}
	svc := NewEmailVerificationService(
		&config.MailConfig{
			SMTPHost:     "smtp.qq.com",
			SMTPPort:     465,
			SMTPUsername: "1679917972@qq.com",
			SMTPPassword: "test-only-not-a-real-code",
			FromAddress:  "1679917972@qq.com",
		},
		rdb,
		&stubEmailUserService{byEmail: map[string]*types.User{}},
	)
	// Capture codes instead of sending real email.
	svc.sender = func(_ context.Context, to, code string) error {
		sent = append(sent, to+":"+code)
		return nil
	}
	return svc, mr, &sent
}

func readStoredCode(t *testing.T, mr *miniredis.Miniredis, email string) string {
	t.Helper()
	code, err := mr.Get(verificationCodeKey(email))
	if err != nil {
		t.Fatalf("stored code for %s not found: %v", email, err)
	}
	return code
}

func TestEmailVerification_SendAndVerifyOnce(t *testing.T) {
	svc, mr, sent := newTestEmailVerificationService(t)
	ctx := context.Background()
	email := "alice@qq.com"

	if err := svc.SendCode(ctx, email, "1.2.3.4"); err != nil {
		t.Fatalf("SendCode: %v", err)
	}
	if len(*sent) != 1 {
		t.Fatalf("want 1 sent email, got %d", len(*sent))
	}

	// Wrong code fails, and the stored code survives the retry.
	code := readStoredCode(t, mr, email)
	if err := svc.VerifyCode(ctx, email, "000000"); !errors.Is(err, ErrCodeMismatch) {
		t.Fatalf("wrong code: want ErrCodeMismatch, got %v", err)
	}
	if err := svc.VerifyCode(ctx, email, code); err != nil {
		t.Fatalf("correct code after a wrong attempt must verify: %v", err)
	}
	// One-time use: the second verification finds nothing.
	if err := svc.VerifyCode(ctx, email, code); !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("consumed code: want ErrCodeExpired, got %v", err)
	}
}

func TestEmailVerification_Cooldown(t *testing.T) {
	svc, _, _ := newTestEmailVerificationService(t)
	ctx := context.Background()
	email := "bob@qq.com"

	if err := svc.SendCode(ctx, email, "1.2.3.4"); err != nil {
		t.Fatalf("first SendCode: %v", err)
	}
	if err := svc.SendCode(ctx, email, "1.2.3.4"); !errors.Is(err, ErrCodeCooldown) {
		t.Fatalf("second SendCode within 60s: want ErrCodeCooldown, got %v", err)
	}
}

func TestEmailVerification_ExpiresAfterTenMinutes(t *testing.T) {
	svc, mr, _ := newTestEmailVerificationService(t)
	ctx := context.Background()
	email := "carol@qq.com"

	if err := svc.SendCode(ctx, email, "1.2.3.4"); err != nil {
		t.Fatalf("SendCode: %v", err)
	}
	code := readStoredCode(t, mr, email)
	mr.FastForward(11 * time.Minute)
	if err := svc.VerifyCode(ctx, email, code); !errors.Is(err, ErrCodeExpired) {
		t.Fatalf("code after 11 minutes: want ErrCodeExpired, got %v", err)
	}
}

func TestEmailVerification_DailyLimitPerEmail(t *testing.T) {
	svc, mr, _ := newTestEmailVerificationService(t)
	ctx := context.Background()
	email := "dave@qq.com"

	for i := 0; i < verificationCodeDailyLimitPerEmail; i++ {
		if err := svc.SendCode(ctx, email, "1.2.3.4"); err != nil {
			t.Fatalf("SendCode #%d: %v", i+1, err)
		}
		// Skip past the 60-second cooldown for the next send.
		mr.FastForward(61 * time.Second)
	}
	if err := svc.SendCode(ctx, email, "1.2.3.4"); !errors.Is(err, ErrCodeDailyLimit) {
		t.Fatalf("11th send: want ErrCodeDailyLimit, got %v", err)
	}
}

func TestEmailVerification_DailyLimitPerIP(t *testing.T) {
	svc, _, _ := newTestEmailVerificationService(t)
	ctx := context.Background()

	// 30 different emails from the same IP: no per-email cooldown
	// conflict, but the per-IP daily cap is hit at 30.
	for i := 0; i < verificationCodeDailyLimitPerIP; i++ {
		email := fmt.Sprintf("user%d@qq.com", i)
		if err := svc.SendCode(ctx, email, "9.9.9.9"); err != nil {
			t.Fatalf("SendCode #%d: %v", i+1, err)
		}
	}
	if err := svc.SendCode(ctx, "extra@qq.com", "9.9.9.9"); !errors.Is(err, ErrCodeDailyLimit) {
		t.Fatalf("31st send from same IP: want ErrCodeDailyLimit, got %v", err)
	}
	// A different IP is unaffected.
	if err := svc.SendCode(ctx, "other@qq.com", "8.8.8.8"); err != nil {
		t.Fatalf("send from another IP must succeed: %v", err)
	}
}

func TestEmailVerification_AlreadyRegisteredSkipsSending(t *testing.T) {
	svc, mr, sent := newTestEmailVerificationService(t)
	ctx := context.Background()
	email := "registered@qq.com"

	// Mark the email as already registered in the stub.
	svc.userService = &stubEmailUserService{byEmail: map[string]*types.User{
		email: {ID: "u1", Email: email},
	}}

	if err := svc.SendCode(ctx, email, "1.2.3.4"); err != nil {
		t.Fatalf("SendCode for registered email must return success: %v", err)
	}
	if len(*sent) != 0 {
		t.Fatalf("registered email must not receive a code, got %d sends", len(*sent))
	}
	if mr.Exists(verificationCodeKey(email)) {
		t.Fatalf("no code may be stored for a registered email")
	}
}

func TestEmailVerification_NotConfiguredAndBadEmail(t *testing.T) {
	ctx := context.Background()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	unconfigured := NewEmailVerificationService(nil, rdb, nil)
	if err := unconfigured.SendCode(ctx, "a@example.com", "1.2.3.4"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("nil mail config: want ErrMailNotConfigured, got %v", err)
	}
	if err := unconfigured.VerifyCode(ctx, "a@example.com", "123456"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("nil mail config verify: want ErrMailNotConfigured, got %v", err)
	}

	svc, _, _ := newTestEmailVerificationService(t)
	if err := svc.SendCode(ctx, "not-an-email", "1.2.3.4"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("bad email: want ErrInvalidEmail, got %v", err)
	}
	if err := svc.SendCode(ctx, "Alice <alice@qq.com>", "1.2.3.4"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("display-name email: want ErrInvalidEmail, got %v", err)
	}
}

func TestEmailVerification_NonQQEmailRejected(t *testing.T) {
	svc, mr, sent := newTestEmailVerificationService(t)
	ctx := context.Background()

	// A non-QQ address is rejected before any code is stored or sent.
	if err := svc.SendCode(ctx, "someone@gmail.com", "1.2.3.4"); !errors.Is(err, ErrNonQQEmail) {
		t.Fatalf("non-QQ email: want ErrNonQQEmail, got %v", err)
	}
	if len(*sent) != 0 {
		t.Fatalf("non-QQ email must not receive a code, got %d sends", len(*sent))
	}
	if mr.Exists(verificationCodeKey("someone@gmail.com")) {
		t.Fatalf("no code may be stored for a non-QQ email")
	}

	// A QQ address (case-insensitive) still works.
	if err := svc.SendCode(ctx, "Someone@QQ.COM", "1.2.3.4"); err != nil {
		t.Fatalf("QQ email: %v", err)
	}
	if len(*sent) != 1 {
		t.Fatalf("want 1 sent email for the QQ address, got %d", len(*sent))
	}
}
