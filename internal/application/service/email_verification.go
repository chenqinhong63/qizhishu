package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"math/big"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Email verification codes for public registration.
//
// The code is a 6-digit number stored in Redis: 10 minutes valid,
// one-time use (deleted on successful verification). Sending is
// rate-limited: 60 seconds cooldown per email, 10 sends per email
// per day, 30 sends per client IP per day. The sender is QQ Mail
// SMTP (free); the credential is the 16-digit QQ Mail authorization
// code, NOT the QQ login password, and it only ever comes from the
// MAIL_SMTP_PASSWORD environment variable — never from the repo.
//
// Already-registered emails get the same success response as a real
// send (without any email being sent), so the endpoint never reveals
// whether an email is registered.

const (
	// verificationCodeTTL is how long a code stays valid after sending.
	verificationCodeTTL = 10 * time.Minute
	// verificationCodeCooldown is the minimum gap between two sends to
	// the same email address.
	verificationCodeCooldown = 60 * time.Second
	// verificationCodeDailyLimitPerEmail caps sends to one address per day.
	verificationCodeDailyLimitPerEmail = 10
	// verificationCodeDailyLimitPerIP caps sends from one client IP per day.
	verificationCodeDailyLimitPerIP = 30
	// verificationCodeLength is the number of digits in a code.
	verificationCodeLength = 6
)

var (
	// ErrInvalidEmail means the supplied address is not a bare email address.
	ErrInvalidEmail = errors.New("invalid email address")
	// ErrNonQQEmail means the address is not a QQ Mail address.
	// Registration is restricted to QQ Mail.
	ErrNonQQEmail = errors.New("only QQ Mail is supported for registration")
	// ErrMailNotConfigured means the mail section is missing host,
	// username or password, so no code can be sent or verified.
	ErrMailNotConfigured = errors.New("mail service is not configured")
	// ErrCodeCooldown means the same email asked for a code within
	// the 60-second cooldown window.
	ErrCodeCooldown = errors.New("verification code requested too frequently")
	// ErrCodeDailyLimit means the per-email or per-IP daily cap was hit.
	ErrCodeDailyLimit = errors.New("daily verification code limit reached")
	// ErrCodeExpired means no code exists for the email (never sent or
	// already expired) or it was already consumed.
	ErrCodeExpired = errors.New("verification code expired or not found")
	// ErrCodeMismatch means a code exists but the supplied one differs.
	// The stored code is kept so the user can retry until it expires.
	ErrCodeMismatch = errors.New("verification code is incorrect")
)

// EmailVerificationService sends and verifies registration codes.
type EmailVerificationService struct {
	mail        *config.MailConfig
	redis       *redis.Client
	userService interfaces.UserService
	// sender delivers the code email. Defaults to sendMail (real SMTP);
	// tests override it to capture codes without touching the network.
	sender func(ctx context.Context, to, code string) error
}

// NewEmailVerificationService builds the service. mail may be nil (no
// mail section in config) and rdb may be nil (Lite mode without Redis);
// both cases make the service report ErrMailNotConfigured instead of
// panicking. userService may be nil in legacy test fixtures, in which
// case the already-registered check is skipped.
func NewEmailVerificationService(mail *config.MailConfig, rdb *redis.Client, userService interfaces.UserService) *EmailVerificationService {
	svc := &EmailVerificationService{mail: mail, redis: rdb, userService: userService}
	svc.sender = svc.sendMail
	return svc
}

// Configured reports whether the service can actually send codes.
func (s *EmailVerificationService) Configured() bool {
	return s != nil && s.redis != nil && s.mail != nil &&
		strings.TrimSpace(s.mail.SMTPHost) != "" &&
		strings.TrimSpace(s.mail.SMTPUsername) != "" &&
		strings.TrimSpace(s.mail.SMTPPassword) != ""
}

// emailVerificationKey builds a Redis key, suffixed with
// WEKNORA_REDIS_NAMESPACE when set (same convention as system
// settings), so deployments sharing one Redis don't cross-talk.
func emailVerificationKey(parts ...string) string {
	key := strings.Join(append([]string{"email_verification"}, parts...), ":")
	if ns := strings.TrimSpace(os.Getenv("WEKNORA_REDIS_NAMESPACE")); ns != "" {
		key += ":" + ns
	}
	return key
}

func verificationCodeKey(email string) string {
	return emailVerificationKey("code", email)
}

func verificationCooldownKey(email string) string {
	return emailVerificationKey("cooldown", email)
}

func verificationDailyEmailKey(email, day string) string {
	return emailVerificationKey("daily", "email", email, day)
}

func verificationDailyIPKey(ip, day string) string {
	return emailVerificationKey("daily", "ip", ip, day)
}

// normalizeEmail lower-cases and trims an address, and rejects anything
// that is not a bare address (display names are not accepted).
func normalizeEmail(email string) (string, error) {
	normalized := strings.TrimSpace(strings.ToLower(email))
	addr, err := mail.ParseAddress(normalized)
	if err != nil || addr.Address != normalized {
		return "", ErrInvalidEmail
	}
	return normalized, nil
}

// IsQQEmail reports whether the address is a QQ Mail address
// (case-insensitive @qq.com domain). Registration is restricted to
// QQ Mail, so this gates both sending codes and registering.
func IsQQEmail(email string) bool {
	return strings.HasSuffix(strings.TrimSpace(strings.ToLower(email)), "@qq.com")
}

// SendCode sends a 6-digit registration code to the given email.
// Already-registered emails return nil without sending anything, so
// callers cannot probe whether an address is registered.
func (s *EmailVerificationService) SendCode(ctx context.Context, email, clientIP string) error {
	if !s.Configured() {
		return ErrMailNotConfigured
	}
	normalized, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	if !IsQQEmail(normalized) {
		return ErrNonQQEmail
	}

	// Already registered: pretend success, send nothing.
	if s.userService != nil {
		if existing, _ := s.userService.GetUserByEmail(ctx, normalized); existing != nil {
			logger.Infof(ctx, "[email-verification] code requested for registered email, skipped sending")
			return nil
		}
	}

	// 60-second cooldown per email.
	cooldownExists, err := s.redis.Exists(ctx, verificationCooldownKey(normalized)).Result()
	if err != nil {
		logger.Errorf(ctx, "[email-verification] failed to check cooldown: %v", err)
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	if cooldownExists > 0 {
		return ErrCodeCooldown
	}

	// Daily caps (checked before incrementing).
	day := time.Now().Format("20060102")
	emailCount, err := s.redis.Get(ctx, verificationDailyEmailKey(normalized, day)).Int64()
	if err != nil && err != redis.Nil {
		logger.Errorf(ctx, "[email-verification] failed to check daily email limit: %v", err)
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	if emailCount >= verificationCodeDailyLimitPerEmail {
		return ErrCodeDailyLimit
	}
	ipCount, err := s.redis.Get(ctx, verificationDailyIPKey(clientIP, day)).Int64()
	if err != nil && err != redis.Nil {
		logger.Errorf(ctx, "[email-verification] failed to check daily IP limit: %v", err)
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	if ipCount >= verificationCodeDailyLimitPerIP {
		return ErrCodeDailyLimit
	}

	// Generate a 6-digit code (crypto/rand; leading zeros allowed).
	max := big.NewInt(1000000)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		logger.Errorf(ctx, "[email-verification] failed to generate code: %v", err)
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())

	// Store the code, the cooldown marker and the daily counters.
	if err := s.redis.Set(ctx, verificationCodeKey(normalized), code, verificationCodeTTL).Err(); err != nil {
		logger.Errorf(ctx, "[email-verification] failed to store code: %v", err)
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	if err := s.redis.Set(ctx, verificationCooldownKey(normalized), "1", verificationCodeCooldown).Err(); err != nil {
		logger.Errorf(ctx, "[email-verification] failed to store cooldown: %v", err)
		_ = s.redis.Del(ctx, verificationCodeKey(normalized)).Err()
		return fmt.Errorf("failed to send verification code: %w", err)
	}
	s.incrDailyCounter(ctx, verificationDailyEmailKey(normalized, day))
	s.incrDailyCounter(ctx, verificationDailyIPKey(clientIP, day))

	// Send the email. On failure, drop the code and cooldown so the
	// user can retry immediately; the daily counters stay incremented.
	if err := s.sender(ctx, normalized, code); err != nil {
		logger.Errorf(ctx, "[email-verification] failed to send email: %v", err)
		_ = s.redis.Del(ctx, verificationCodeKey(normalized), verificationCooldownKey(normalized)).Err()
		return fmt.Errorf("failed to send verification code: %w", err)
	}

	// Never log the code itself — only the destination and outcome.
	logger.Infof(ctx, "[email-verification] verification code sent to %s", normalized)
	return nil
}

// incrDailyCounter increments a daily counter, setting a 24h expiry on
// first use. Errors are logged but not fatal to sending.
func (s *EmailVerificationService) incrDailyCounter(ctx context.Context, key string) {
	count, err := s.redis.Incr(ctx, key).Result()
	if err != nil {
		logger.Errorf(ctx, "[email-verification] failed to increment daily counter %s: %v", key, err)
		return
	}
	if count == 1 {
		_ = s.redis.Expire(ctx, key, 24*time.Hour).Err()
	}
}

// VerifyCode checks a code. A matching code is consumed (one-time use).
// A missing code means expired / never sent / already consumed.
// A wrong code is kept so the user can retry until it expires.
func (s *EmailVerificationService) VerifyCode(ctx context.Context, email, code string) error {
	if !s.Configured() {
		return ErrMailNotConfigured
	}
	normalized, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	if s.redis == nil {
		return ErrMailNotConfigured
	}

	stored, err := s.redis.Get(ctx, verificationCodeKey(normalized)).Result()
	if err != nil {
		if err == redis.Nil {
			return ErrCodeExpired
		}
		logger.Errorf(ctx, "[email-verification] failed to read code: %v", err)
		return fmt.Errorf("failed to verify code: %w", err)
	}
	if len(code) != len(stored) || subtle.ConstantTimeCompare([]byte(code), []byte(stored)) != 1 {
		return ErrCodeMismatch
	}
	// Consume the code. If another request consumed it first, GETDEL
	// returns empty — treat that as expired.
	deleted, err := s.redis.GetDel(ctx, verificationCodeKey(normalized)).Result()
	if err != nil && err != redis.Nil {
		logger.Errorf(ctx, "[email-verification] failed to consume code: %v", err)
		return fmt.Errorf("failed to verify code: %w", err)
	}
	if deleted == "" {
		return ErrCodeExpired
	}
	return nil
}

// sendMail delivers the code via SMTP over implicit TLS (port 465).
// The From address must be the mailbox itself (QQ requirement).
func (s *EmailVerificationService) sendMail(ctx context.Context, to, code string) error {
	host := strings.TrimSpace(s.mail.SMTPHost)
	port := s.mail.SMTPPort
	if port <= 0 || port > 65535 {
		port = 465
	}
	from := strings.TrimSpace(s.mail.FromAddress)
	if from == "" {
		from = strings.TrimSpace(s.mail.SMTPUsername)
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tlsConn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: host})
	if err != nil {
		return fmt.Errorf("SMTP dial failed: %w", err)
	}
	client, err := smtp.NewClient(tlsConn, host)
	if err != nil {
		return fmt.Errorf("SMTP client failed: %w", err)
	}
	defer func() { _ = client.Quit() }()

	auth := smtp.PlainAuth("", strings.TrimSpace(s.mail.SMTPUsername), s.mail.SMTPPassword, host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("SMTP auth failed: %w", err)
	}
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("SMTP MAIL FROM failed: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("SMTP RCPT TO failed: %w", err)
	}
	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA failed: %w", err)
	}
	defer func() { _ = wc.Close() }()

	subject := mime.QEncoding.Encode("utf-8", "【企知枢】注册验证码")
	body := "您好，欢迎注册企知枢！\r\n" +
		"\r\n" +
		"您的注册验证码是：" + code + "，10 分钟内有效，请尽快完成注册。\r\n" +
		"\r\n" +
		"企知枢是您企业的 AI 知识库与智能助手，注册后即可使用知识问答、文档管理、会议纪要等功能。\r\n" +
		"\r\n" +
		"如果不是您本人操作，请忽略这封邮件。\r\n" +
		"收不到验证码时请查看垃圾箱。"
	msg := "From: " + from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" + body + "\r\n"
	if _, err := wc.Write([]byte(msg)); err != nil {
		return fmt.Errorf("SMTP write failed: %w", err)
	}
	return nil
}
