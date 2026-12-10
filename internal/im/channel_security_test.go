package im

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestDingtalkOnlySupportsStream(t *testing.T) {
	service := &Service{}
	channel := &IMChannel{Platform: "dingtalk", Mode: "webhook"}
	// No database/connection factory is installed: reject before persistence or IO.
	require.Error(t, service.CreateChannel(channel))
	require.Error(t, service.UpdateChannel(channel))
	require.Error(t, service.StartChannel(channel))
	channel.Mode = "websocket"
	require.NoError(t, validateChannelTransport(channel))
	channel.Mode = ""
	require.NoError(t, validateChannelTransport(channel))
	channel.Platform = "slack"
	channel.Mode = "webhook"
	require.NoError(t, validateChannelTransport(channel))
}

func TestTelegramRequiresBotToken(t *testing.T) {
	service := &Service{}
	for _, creds := range []types.JSON{
		nil,
		types.JSON("{}"),
		types.JSON(`{"bot_token":""}`),
		types.JSON(`{"bot_token":"   "}`),
		types.JSON(`{"other":"x"}`),
		types.JSON(`not-json`),
	} {
		channel := &IMChannel{Platform: "telegram", Credentials: creds}
		// Validation runs before any persistence or IO, so a zero Service is enough.
		require.ErrorIs(t, service.CreateChannel(channel), ErrTelegramBotTokenRequired)
		require.ErrorIs(t, service.UpdateChannel(channel), ErrTelegramBotTokenRequired)
		require.ErrorIs(t, service.StartChannel(channel), ErrTelegramBotTokenRequired)
	}
}

func TestTelegramWithBotTokenPassesTransportValidation(t *testing.T) {
	channel := &IMChannel{
		Platform:    "telegram",
		Mode:        "websocket",
		Credentials: types.JSON(`{"bot_token":"123456:ABC"}`),
	}
	require.NoError(t, validateChannelTransport(channel))
}

func TestNonTelegramPlatformsDoNotRequireBotToken(t *testing.T) {
	channel := &IMChannel{Platform: "slack", Mode: "webhook", Credentials: types.JSON("{}")}
	require.NoError(t, validateChannelTransport(channel))
}
