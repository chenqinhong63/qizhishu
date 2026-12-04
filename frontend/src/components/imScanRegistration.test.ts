import assert from 'node:assert/strict'
import { test } from 'node:test'

import {
  ScanFatalError,
  useScanRegistration,
  type ScanPollResult,
  type ScanStartResult,
} from './imScanRegistration.ts'

// A manual scheduler: tasks run only when the test says so.
function makeClock() {
  let nowMs = 1_000_000
  const tasks: Array<{ id: number; fn: () => void; ms: number }> = []
  let nextId = 1
  return {
    now: () => nowMs,
    advance(ms: number) {
      nowMs += ms
    },
    schedule: (fn: () => void, ms: number) => {
      const id = nextId++
      tasks.push({ id, fn, ms })
      return id
    },
    cancel: (h: unknown) => {
      const i = tasks.findIndex((t) => t.id === h)
      if (i >= 0) tasks.splice(i, 1)
    },
    pending: () => tasks.length,
    lastDelay: () => tasks[tasks.length - 1]?.ms,
    /** Run the next scheduled task and let its promise chain settle. */
    async tick() {
      const t = tasks.shift()
      assert.ok(t, 'expected a scheduled poll')
      t.fn()
      for (let i = 0; i < 5; i++) await Promise.resolve()
    },
  }
}

const START: ScanStartResult = { qrContent: 'https://x/qr', code: 'dev-1', intervalSec: 5, expiresInSec: 600 }

function setup(pollResults: Array<ScanPollResult | Error>, start: ScanStartResult = START) {
  const clock = makeClock()
  const confirmed: Array<Record<string, string>> = []
  const polledWith: string[] = []
  let i = 0
  const flow = useScanRegistration({
    start: async () => start,
    poll: async (code) => {
      polledWith.push(code)
      const r = pollResults[Math.min(i++, pollResults.length - 1)]
      if (r instanceof Error) throw r
      return r
    },
    renderQr: async (text) => `data:image/png;base64,${text}`,
    onConfirmed: (c) => confirmed.push(c),
    schedule: clock.schedule,
    cancel: clock.cancel,
    now: clock.now,
  })
  return { flow, clock, confirmed, polledWith }
}

test('begin renders the QR locally, goes to wait and schedules the first poll', async () => {
  const { flow, clock } = setup([{ status: 'wait' }])
  await flow.begin()
  assert.equal(flow.status.value, 'wait')
  assert.equal(flow.qrImgUrl.value, 'data:image/png;base64,https://x/qr')
  assert.equal(flow.qrContent.value, 'https://x/qr')
  assert.equal(clock.pending(), 1)
  assert.equal(clock.lastDelay(), 5000)
})

test('polls with the code from start and keeps waiting while pending', async () => {
  const { flow, clock, polledWith } = setup([{ status: 'wait' }, { status: 'scaned' }, { status: 'wait' }])
  await flow.begin()
  await clock.tick()
  assert.equal(flow.status.value, 'wait')
  await clock.tick()
  assert.equal(flow.status.value, 'scaned')
  await clock.tick()
  assert.equal(flow.status.value, 'wait')
  assert.deepEqual(polledWith, ['dev-1', 'dev-1', 'dev-1'])
  assert.equal(clock.pending(), 1)
})

test('confirmed hands credentials over once, clears the QR and stops polling', async () => {
  const { flow, clock, confirmed } = setup([{ status: 'wait' }, { status: 'confirmed', credentials: { app_id: 'a', app_secret: 's' } }])
  await flow.begin()
  await clock.tick()
  await clock.tick()
  assert.equal(flow.status.value, 'confirmed')
  assert.equal(flow.qrImgUrl.value, '')
  assert.deepEqual(confirmed, [{ app_id: 'a', app_secret: 's' }])
  assert.equal(clock.pending(), 0)
})

test('confirmed without credentials is a failure, not a success', async () => {
  const { flow, clock, confirmed } = setup([{ status: 'confirmed' }])
  await flow.begin()
  await clock.tick()
  assert.equal(flow.status.value, 'failed')
  assert.equal(confirmed.length, 0)
})

for (const terminal of ['expired', 'denied', 'failed'] as const) {
  test(`${terminal} stops polling and clears the QR`, async () => {
    const { flow, clock, confirmed } = setup([{ status: terminal }])
    await flow.begin()
    await clock.tick()
    assert.equal(flow.status.value, terminal)
    assert.equal(flow.qrImgUrl.value, '')
    assert.equal(clock.pending(), 0)
    assert.equal(confirmed.length, 0)
  })
}

test('slow_down style interval from the server widens the poll delay', async () => {
  const { flow, clock } = setup([{ status: 'wait', intervalSec: 10 }])
  await flow.begin()
  await clock.tick()
  assert.equal(clock.lastDelay(), 10000)
})

test('interval is never shorter than the 2s floor', async () => {
  const { flow, clock } = setup([{ status: 'wait' }], { ...START, intervalSec: 1 })
  await flow.begin()
  assert.equal(clock.lastDelay(), 2000)
})

test('QR expires client-side once the deadline passes, without another request', async () => {
  const { flow, clock, polledWith } = setup([{ status: 'wait' }], { ...START, expiresInSec: 60 })
  await flow.begin()
  clock.advance(61_000)
  await clock.tick()
  assert.equal(flow.status.value, 'expired')
  assert.equal(polledWith.length, 0)
})

test('transient poll errors are retried, then give up with error', async () => {
  const boom = new Error('network')
  const { flow, clock, polledWith } = setup([boom])
  await flow.begin()
  for (let n = 0; n < 3; n++) {
    await clock.tick()
    assert.equal(flow.status.value, 'wait', `still waiting after error ${n + 1}`)
  }
  await clock.tick()
  assert.equal(flow.status.value, 'error')
  assert.equal(polledWith.length, 4)
  assert.equal(clock.pending(), 0)
})

test('a successful poll resets the error counter', async () => {
  const boom = new Error('network')
  const { flow, clock } = setup([boom, boom, boom, { status: 'wait' }, boom, boom, boom, { status: 'wait' }])
  await flow.begin()
  for (let n = 0; n < 8; n++) await clock.tick()
  assert.equal(flow.status.value, 'wait')
})

test('ScanFatalError stops at once and exposes the reason', async () => {
  const { flow, clock } = setup([new ScanFatalError('larkTenant')])
  await flow.begin()
  await clock.tick()
  assert.equal(flow.status.value, 'failed')
  assert.equal(flow.failReason.value, 'larkTenant')
  assert.equal(clock.pending(), 0)
})

test('start failure ends in error with no QR', async () => {
  const clock = makeClock()
  const flow = useScanRegistration({
    start: async () => {
      throw new Error('502')
    },
    poll: async () => ({ status: 'wait' }),
    renderQr: async () => 'x',
    onConfirmed: () => {},
    schedule: clock.schedule,
    cancel: clock.cancel,
    now: clock.now,
  })
  await flow.begin()
  assert.equal(flow.status.value, 'error')
  assert.equal(flow.qrImgUrl.value, '')
  assert.equal(clock.pending(), 0)
})

test('stop() cancels the timer and ignores a response that arrives afterwards', async () => {
  let release: (r: ScanPollResult) => void = () => {}
  const clock = makeClock()
  const confirmed: Array<Record<string, string>> = []
  const flow = useScanRegistration({
    start: async () => START,
    poll: () => new Promise<ScanPollResult>((res) => (release = res)),
    renderQr: async () => 'img',
    onConfirmed: (c) => confirmed.push(c),
    schedule: clock.schedule,
    cancel: clock.cancel,
    now: clock.now,
  })
  await flow.begin()
  await clock.tick() // poll is now in flight
  flow.stop()
  release({ status: 'confirmed', credentials: { app_id: 'late' } })
  for (let i = 0; i < 5; i++) await Promise.resolve()
  assert.equal(confirmed.length, 0, 'late confirmation from a stopped flow must be dropped')
  assert.equal(clock.pending(), 0)
})

test('restarting supersedes the previous flow', async () => {
  const { flow, clock, polledWith } = setup([{ status: 'wait' }])
  await flow.begin()
  await flow.begin()
  assert.equal(clock.pending(), 1, 'only one poll timer may be alive')
  await clock.tick()
  assert.equal(polledWith.length, 1)
})

test('reset() returns to idle and clears the QR', async () => {
  const { flow, clock } = setup([{ status: 'wait' }])
  await flow.begin()
  flow.reset()
  assert.equal(flow.status.value, 'idle')
  assert.equal(flow.qrImgUrl.value, '')
  assert.equal(clock.pending(), 0)
})
