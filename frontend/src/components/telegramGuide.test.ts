import assert from 'node:assert/strict'
import test from 'node:test'

import { TELEGRAM_BOTFATHER_URL, TELEGRAM_GUIDE_I18N_KEYS } from './telegramGuide.ts'
import { renderQrDataUrl } from '../utils/qrImage.ts'
import { LOCALE_BUNDLES, getLocaleValueAtPath } from '../i18n/localeKeyAudit.ts'

test('telegram guide QR encodes the BotFather link', async () => {
  assert.equal(TELEGRAM_BOTFATHER_URL, 'https://t.me/BotFather')
  const dataUrl = await renderQrDataUrl(TELEGRAM_BOTFATHER_URL)
  assert.match(dataUrl, /^data:image\/png;base64,/)
})

test('telegram guide copy exists in every locale', () => {
  for (const key of TELEGRAM_GUIDE_I18N_KEYS) {
    for (const [locale, bundle] of Object.entries(LOCALE_BUNDLES)) {
      const value = getLocaleValueAtPath(bundle, `agentEditor.im.${key}`)
      assert.equal(typeof value, 'string', `${locale}: missing agentEditor.im.${key}`)
      assert.ok((value as string).length > 0, `${locale}: empty agentEditor.im.${key}`)
    }
  }
})

// M1 (code review): the title must say the QR code opens BotFather, not
// that it creates a bot — Telegram has no scan-to-create-bot API, and the
// guide intro already says so. A misleading title is what users see first.
test('telegram guide title says "open BotFather", not "create a bot"', () => {
  const expected: Record<keyof typeof LOCALE_BUNDLES, string> = {
    'en-US': 'Scan to open BotFather',
    'zh-CN': '扫码打开 BotFather',
    'zh-TW': '掃碼開啟 BotFather',
    'ko-KR': 'QR로 BotFather 열기',
    'ru-RU': 'Открыть BotFather по QR-коду',
    'ja-JP': 'QRコードで BotFather を開く',
  }
  for (const [locale, want] of Object.entries(expected)) {
    const value = getLocaleValueAtPath(
      LOCALE_BUNDLES[locale as keyof typeof LOCALE_BUNDLES],
      'agentEditor.im.telegramGuideTitle',
    )
    assert.equal(value, want, `${locale}: telegramGuideTitle`)
  }
})
