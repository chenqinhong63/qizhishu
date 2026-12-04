import { ref } from 'vue'

// Scan-to-create-bot flow shared by Feishu and DingTalk:
//   start()  → backend returns a QR link + an opaque code
//   poll()   → called every few seconds until the user confirms in the phone app
// On success the platform credentials are handed to onConfirmed().

export type ScanStatus =
  | 'idle'
  | 'loading'
  | 'wait'
  | 'scaned'
  | 'confirmed'
  | 'expired'
  | 'denied'
  | 'failed'
  | 'error'

export interface ScanStartResult {
  qrContent: string
  code: string
  intervalSec?: number
  expiresInSec?: number
}

export interface ScanPollResult {
  status: string
  credentials?: Record<string, string>
  intervalSec?: number
}

/** Throw from poll() to stop the flow at once; reason is an i18n-friendly key. */
export class ScanFatalError extends Error {
  readonly reason: string
  constructor(reason: string) {
    super(reason)
    this.name = 'ScanFatalError'
    this.reason = reason
  }
}

export interface ScanRegistrationOptions {
  start: () => Promise<ScanStartResult>
  poll: (code: string) => Promise<ScanPollResult>
  renderQr: (text: string) => Promise<string>
  onConfirmed: (credentials: Record<string, string>) => void
  /** Injected for tests. */
  schedule?: (fn: () => void, ms: number) => unknown
  cancel?: (handle: unknown) => void
  now?: () => number
}

const DEFAULT_INTERVAL_SEC = 3
const MIN_INTERVAL_SEC = 2
const MAX_CONSECUTIVE_ERRORS = 4
const TERMINAL: ReadonlySet<string> = new Set(['expired', 'denied', 'failed'])

export function useScanRegistration(opts: ScanRegistrationOptions) {
  const schedule = opts.schedule ?? ((fn, ms) => setTimeout(fn, ms))
  const cancel = opts.cancel ?? ((h) => clearTimeout(h as ReturnType<typeof setTimeout>))
  const now = opts.now ?? Date.now

  const status = ref<ScanStatus>('idle')
  const qrImgUrl = ref('')
  const qrContent = ref('')
  const failReason = ref('')

  // Bumped on every start()/stop() so a late response from an old flow is ignored.
  let generation = 0
  let timer: unknown = null
  let code = ''
  let intervalMs = DEFAULT_INTERVAL_SEC * 1000
  let deadline = 0
  let errors = 0

  function clearTimer() {
    if (timer !== null) {
      cancel(timer)
      timer = null
    }
  }

  function stop() {
    generation++
    clearTimer()
  }

  function reset() {
    stop()
    status.value = 'idle'
    qrImgUrl.value = ''
    qrContent.value = ''
    failReason.value = ''
    code = ''
  }

  function toInterval(sec?: number): number {
    const s = Number.isFinite(sec) && (sec as number) > 0 ? (sec as number) : DEFAULT_INTERVAL_SEC
    return Math.max(s, MIN_INTERVAL_SEC) * 1000
  }

  function finish(next: ScanStatus, reason = '') {
    stop()
    status.value = next
    failReason.value = reason
    if (next !== 'wait' && next !== 'scaned') {
      qrImgUrl.value = ''
    }
  }

  function scheduleNext(gen: number) {
    clearTimer()
    timer = schedule(() => void pollOnce(gen), intervalMs)
  }

  async function pollOnce(gen: number) {
    if (gen !== generation) return
    if (deadline > 0 && now() > deadline) {
      finish('expired')
      return
    }
    let res: ScanPollResult
    try {
      res = await opts.poll(code)
    } catch (e) {
      if (gen !== generation) return
      if (e instanceof ScanFatalError) {
        finish('failed', e.reason)
        return
      }
      errors++
      if (errors >= MAX_CONSECUTIVE_ERRORS) {
        finish('error')
        return
      }
      scheduleNext(gen)
      return
    }
    if (gen !== generation) return
    errors = 0

    if (res.intervalSec) intervalMs = toInterval(res.intervalSec)

    if (res.status === 'confirmed') {
      const creds = res.credentials
      if (!creds || Object.keys(creds).length === 0) {
        finish('failed')
        return
      }
      finish('confirmed')
      opts.onConfirmed(creds)
      return
    }
    if (TERMINAL.has(res.status)) {
      finish(res.status as ScanStatus)
      return
    }
    status.value = res.status === 'scaned' ? 'scaned' : 'wait'
    scheduleNext(gen)
  }

  async function begin() {
    stop()
    const gen = generation
    status.value = 'loading'
    qrImgUrl.value = ''
    qrContent.value = ''
    failReason.value = ''
    errors = 0
    try {
      const started = await opts.start()
      if (gen !== generation) return
      const img = await opts.renderQr(started.qrContent)
      if (gen !== generation) return
      code = started.code
      qrContent.value = started.qrContent
      qrImgUrl.value = img
      intervalMs = toInterval(started.intervalSec)
      deadline = started.expiresInSec ? now() + started.expiresInSec * 1000 : 0
      status.value = 'wait'
      scheduleNext(gen)
    } catch (e) {
      if (gen !== generation) return
      finish('error', e instanceof ScanFatalError ? e.reason : '')
    }
  }

  return { status, qrImgUrl, qrContent, failReason, begin, stop, reset }
}
