// Telegram BotFather guide (TASK-B5): pure, dependency-free contract bits
// shared by IMChannelPanel.vue and telegramGuide.test.ts.
//
// Telegram has no scan-to-create-bot API: the only official way to create
// a bot is the @BotFather chat, so the guide QR code just opens BotFather.
// The token is pasted back and verified through validateTelegramToken
// (src/api/agent/index.ts), which calls POST /api/v1/im-channels/telegram/validate.

/** Deep link rendered as a QR code in the Telegram guide. */
export const TELEGRAM_BOTFATHER_URL = 'https://t.me/BotFather'

/** i18n keys (under `agentEditor.im`) used by the Telegram guide and the
 * bot_token required check. The locale audit requires the same keys in
 * every locale, so keep this list in sync with the locale files. */
export const TELEGRAM_GUIDE_I18N_KEYS = [
  'telegramGuideTitle',
  'telegramGuideIntro',
  'telegramGuideStep1',
  'telegramGuideStep2',
  'telegramGuideStep3',
  'telegramValidate',
  'telegramValidated',
  'telegramTokenRequired',
  'telegramValidateFailed',
  // S1: shown when saving a Telegram channel whose current token has not
  // been verified yet.
  'telegramValidateFirst',
  // S3: shown when saving a Telegram webhook channel without secret_token.
  'telegramSecretTokenRequired',
] as const
