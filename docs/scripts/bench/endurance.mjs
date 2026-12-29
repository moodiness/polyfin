// Repeated playback on a shared title, with a different resume point for
// each account. Use the same native clients and fixture as the start bench.
import assert from 'node:assert/strict'
import { open } from 'node:fs/promises'
import { setTimeout as sleep } from 'node:timers/promises'

const block = 128 * 1024
const ticks = 10_000_000

async function readRange(file, url, authorization, start, size) {
  const end = start + block - 1
  const response = await fetch(url, {
    headers: { authorization, range: `bytes=${start}-${end}` },
    redirect: 'error',
    signal: AbortSignal.timeout(15000),
  })
  const bytes = Buffer.from(await response.arrayBuffer())
  assert.equal(response.status, 206)
  assert.equal(response.headers.get('content-range'), `bytes ${start}-${end}/${size}`)
  assert.equal(bytes.length, block)
  const expected = Buffer.alloc(block)
  const { bytesRead } = await file.read(expected, 0, block, start)
  assert.equal(bytesRead, block)
  assert(bytes.equals(expected), `incorrect stream bytes at offset ${start}`)
}

// The dashboard must show each account's own pause, then no active plays.
async function checkSessions(api, viewers, itemId) {
  const sessions = await api.get('/admin/api/sessions')
  assert.equal(sessions.length, viewers.length, 'active playbacks')
  for (const { app, position } of viewers) {
    const session = sessions.find((s) => s.user.id === app.userId)
    assert(session?.paused, 'missing paused viewer')
    assert.equal(session.item?.id, itemId, 'shared title')
    assert.equal(session.position, position / ticks, 'paused position')
  }
}

// A long run can outlive a terminal or a CI job. Keep every verified round
// on disk and mark success only after the final diagnostics also passed.
export async function withJournal(path, options, run) {
  if (path === undefined) return run()
  const file = await open(path, 'wx', 0o600)
  const write = (event) => file.writeFile(JSON.stringify(event) + '\n')
  try {
    await write({ event: 'start', ...options, at: new Date().toISOString() })
    const result = await run((sample) => write({ event: 'round', ...sample }))
    await write({ event: 'complete', at: new Date().toISOString() })
    return result
  } finally {
    await file.close()
  }
}

export async function endurance(polyfin, api, apps, itemId, media, rounds, intervalMs = 0, record) {
  const viewers = apps.map((app) => ({ app, position: 0 }))
  assert.equal(new Set(apps.map((app) => app.userId)).size, apps.length)
  const file = await open(media.path)
  const each = (task) => Promise.all(viewers.map(task))
  const report = (viewer, action, changes = {}) =>
    viewer.app.call('POST', '/Sessions/Playing' + action, { ...viewer.play, ...changes })
  const range = (viewer, offset) =>
    readRange(file, viewer.url, viewer.app.authorization(), offset, media.size)
  const samples = []
  const started = performance.now()
  try {
    for (let round = 0; round < rounds; round++) {
      if (round && intervalMs > 0) await sleep(intervalMs)
      const began = performance.now()
      await each(async (viewer) => {
        const { app, position } = viewer
        const detail = await app.get(`/Items/${itemId}?userId=${app.userId}`)
        assert.equal(detail.UserData.PlaybackPositionTicks, position, 'position on reopening')
        const { json: info } = await app.playbackInfo(itemId, position)
        const source = info.MediaSources?.[0]
        assert(source?.SupportsDirectPlay && info.PlaySessionId, 'expected direct playback')
        viewer.previous = viewer.play
        viewer.play = {
          ItemId: itemId,
          MediaSourceId: source.Id,
          PlaySessionId: info.PlaySessionId,
          PlayMethod: 'DirectPlay',
          CanSeek: true,
        }
        const query = new URLSearchParams({
          static: 'true',
          mediaSourceId: source.Id,
          playSessionId: info.PlaySessionId,
        })
        viewer.url = `${polyfin.url}/Videos/${itemId}/stream?${query}`
        await range(viewer, 0)
        await report(viewer, '', { PositionTicks: position })
      })
      const startMs = performance.now() - began
      await sleep(1000)
      const seeking = performance.now()
      await each(async (viewer, i) => {
        // Different offsets reveal accidental sharing of the read position.
        await range(viewer, Math.floor(media.size * 0.7) + i * 1024)
        await report(viewer, '/Progress', { PositionTicks: (250 + i) * ticks })
        await range(viewer, Math.floor(media.size * 0.2) + i * 1024)
        viewer.position = (80 + i * 4 + (round % 3)) * ticks
        await report(viewer, '/Progress', { PositionTicks: viewer.position, IsPaused: true })
        if (viewer.previous) {
          // A delayed stop for the last play must not end the new one.
          await report(viewer, '/Stopped', { ...viewer.previous, PositionTicks: 45 * ticks })
        }
      })
      await checkSessions(api, viewers, itemId)
      const seekMs = performance.now() - seeking
      const stopping = performance.now()
      await each(async (viewer) => {
        viewer.position += ticks
        await report(viewer, '/Progress', { PositionTicks: viewer.position, IsPaused: false })
        // Apps often leave out the position on stop. A last progress timer
        // can still arrive afterwards.
        await report(viewer, '/Stopped')
        await report(viewer, '/Progress', { PositionTicks: 230 * ticks })
        const { Items } = await viewer.app.get('/UserItems/Resume?mediaTypes=Video')
        assert.equal(Items.length, 1, 'Continue Watching')
        assert.equal(Items[0].Id, itemId)
        assert.equal(Items[0].UserData.PlaybackPositionTicks, viewer.position, 'saved resume point')
      })
      await checkSessions(api, [])
      const stopMs = performance.now() - stopping
      const sample = { startMs, seekMs, stopMs, rssMiB: polyfin.usage().rss }
      if (record)
        await record({ round: round + 1, elapsedMs: performance.now() - started, ...sample })
      else samples.push(sample)
      if ((round + 1) % 10 === 0 || round + 1 === rounds)
        console.log(`Verified ${round + 1}/${rounds} rounds with ${apps.length} accounts`)
    }
  } finally {
    await file.close()
  }
  return { viewers: apps.length, rounds, elapsedMs: performance.now() - started, samples }
}

// Verify the same transfers via the server and member dashboards. Run
// after timing, including when a long run has wrapped the history buffer.
export async function checkDiagnostics(api, member, apps, rounds) {
  const path = '/admin/api/statistics/attempts'
  const { items, limit } = await api.get(path)
  assert.equal(items.length, Math.min(rounds * apps.length, limit), 'retained transfers')
  assert.equal(new Set(items.map((a) => a.userId)).size, apps.length, 'accounts in diagnostics')
  for (const { userId } of apps) {
    const own = items.filter((a) => a.userId === userId)
    assert(
      own.length > 0 &&
        own.every(
          (a) => !a.failure && a.firstByteMs != null && a.reportedMs != null && a.stoppedMs != null,
        ),
      'incomplete playback in diagnostics',
    )
    const filtered = await api.get(path + '?user=' + userId)
    assert.deepEqual(
      filtered.items.map((a) => a.id),
      own.map((a) => a.id),
      'administrator account filter',
    )
  }

  // A member cannot use the administrator's filter to read another
  // account, even though both watched the same title in the same app.
  const own = items.filter((a) => a.userId === apps[0].userId)
  const personal = await member.get('/admin/api/account/statistics/attempts?user=' + apps[1].userId)
  assert.equal(personal.items.length, own.length, 'member transfer count')
  for (const [i, row] of personal.items.entries()) {
    assert.equal(row.started, own[i].started, 'member transfer belongs to another account')
    assert.equal(row.id, i + 1, 'member request number')
    assert(
      !row.userId && !row.user && !row.titleId && !row.source && !row.device,
      'private labels in member diagnostics',
    )
  }
}
