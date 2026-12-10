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
