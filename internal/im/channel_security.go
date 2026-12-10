package im

import (
	"errors"
	"fmt"
	"strings"
)

// ErrTelegramBotTokenRequired is returned when a Telegram channel has no
// bot_token credential. It is a sentinel so HTTP handlers can map it to 400
// instead of the generic 500 used for other channel failures.
var ErrTelegramBotTokenRequired = errors.New("telegram bot_token is required")

// ValidateTelegramCredentials checks that the given credentials JSON carries a
// non-empty bot_token. A nil/empty body, malformed JSON, or a blank token all
// fail: without a token the bot identity cannot be established and the
// channel would only fail later, at runtime, inside the long-polling loop.
func ValidateTelegramCredentials(credentials []byte) error {
	creds, err := ParseCredentials(credentials)
	if err != nil {
		return ErrTelegramBotTokenRequired
	}
	if strings.TrimSpace(GetString(creds, "bot_token")) == "" {
		return ErrTelegramBotTokenRequired
	}
	return nil
}

// DingTalk's HTTP signature authenticates a timestamp, not the message body.
// Stream provides the authenticated transport required for message integrity.
func validateChannelTransport(channel *IMChannel) error {
	if channel.Platform == "dingtalk" && ResolveMode(channel, "websocket") != "websocket" {
		return fmt.Errorf("DingTalk requires Stream mode; enable Stream in the DingTalk developer console")
	}
	if channel.Platform == "telegram" {
		if err := ValidateTelegramCredentials(channel.Credentials); err != nil {
			return err
		}
	}
	return nil
}
