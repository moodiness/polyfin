import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AddonHealth, IptvSource, TitleVersions } from '@/api'
import { sourceReport, type ReportData } from './sourceReports.ts'

const privateText = 'https://private.example/film?token=abcd'
const at = '2026-03-02T10:17:30Z'

function read(input: ReportData) {
  const text = sourceReport('0.160.0', input).text()
  assert.doesNotMatch(text, /private|abcd|2026|https:|fictional/)
  const report = JSON.parse(text)
  assert.equal(report.polyfin, '0.160.0')
  assert.equal(report.area, input.area)
  return report
}

test('a current TV listing is distinct from a successful guide download', () => {
  const guide = {
    channels: 10,
    programmes: 70,
    failures: 1,
    fetched: true,
    error: 'channels_unreachable',
    url: privateText,
  }
  const data = {
    channels: 7,
    mapped: 6,
    manual: 2,
    onGuide: 1,
    onOtherGuide: 2,
    gapBeforeNext: 1,
    noNext: 2,
    manualGaps: 1,
    manualMissingIds: 1,
    xmltvId: privateText,
    replayGaps: 1,
    guides: [guide, { ...guide, error: privateText, failures: NaN }],
    title: privateText,
    checkedAt: at,
  }
  const report = read({ area: 'guide', data })
  assert.equal(Object.hasOwn(report, 'profile'), false)
  assert.equal(Object.hasOwn(report, 'channelListIncomplete'), false)
  const partial = read({ area: 'guide', data: { ...data, channelListIncomplete: true } })
  assert.equal(partial.channelListIncomplete, true)
  assert.equal(Object.hasOwn(partial, 'profile'), false)
  assert.equal(partial.onGuide, 1)
  const profile = { channels: 3, mapped: 2, onNow: 0, name: privateText, id: privateText }
  const visible = read({ area: 'guide', data: { ...data, profile } })
  assert.deepEqual(visible.profile, { channels: 3, mapped: 2, onNow: 0 })
  const invalid = { ...profile, channels: -1, mapped: NaN, onNow: Infinity }
  assert.deepEqual(read({ area: 'guide', data: { ...data, profile: invalid } }).profile, {
    channels: null,
    mapped: null,
    onNow: null,
  })
  assert.equal(report.onOtherGuide, 2)
  assert.equal(report.gapBeforeNext, 1)
  assert.equal(report.noNext, 2)
  assert.equal(report.manualMissingIds, 1)
  assert.equal(
    read({ area: 'guide', data: { ...data, manualMissingIds: NaN } }).manualMissingIds,
    null,
  )
  assert.deepEqual(report.guides[0], {
    channels: 10,
    programmes: 70,
    failures: 1,
    fetched: true,
    error: 'channels_unreachable',
  })
  assert.equal(report.guides[1].error, null)
  assert.equal(report.guides[1].failures, null)
})

test('IPTV reports retain counts from a cached list without its address, tuner or credentials', () => {
  const data = {
    address: privateText,
    userAgent: privateText,
    tuner: { device: privateText },
    fetchedAt: at,
    failures: 3,
    error: 'unreachable',
    channels: 65,
    options: { liveTv: true },
    lineup: { channels: 57, shownChannels: 50, mapped: 48, archived: 0 },
  } as IptvSource
  const input = { area: 'iptv', data, enabled: true } as const
  assert.deepEqual(read(input), {
    polyfin: '0.160.0',
    area: 'iptv',
    enabled: true,
    liveTv: true,
    fetched: true,
    failures: 3,
    error: 'unreachable',
    entries: 65,
    channels: 57,
    shown: 50,
    mapped: 48,
    archived: 0,
  })
  const report = sourceReport(privateText, input)
  assert.equal(JSON.parse(report.text()).polyfin, 'unknown')
  assert.equal(report.text({ app: 'Moonfin', counter: '58' }), report.text())
})

test('a partial refresh keeps the previous server count separate from the current stream outcomes', () => {
  const menu = { app: 'Moonfin', at, versions: 12, withTracks: 3, pending: false, elapsedMs: 42 }
  const data = {
    pending: 1,
    pin: { name: privateText, missing: true },
    menus: [
      { ...menu, versions: 4, pending: true, previousVersions: 12, remembered: 'missing' },
      { ...menu, remembered: 'first' },
      { ...menu, versions: 4, incomplete: true, previousVersions: 12 },
      ...Array(5).fill({
        ...menu,
        app: privateText,
        playback: { versions: privateText, withTracks: 24 },
        incomplete: privateText,
        previousVersions: privateText,
        remembered: privateText,
      }),
    ],
    sources: [
      {
        id: privateText,
        name: privateText,
        state: 'known',
        lookupMs: 0,
        streams: [
          'offered',
          'hidden',
          'group',
          'duplicate',
          'mirror',
          'failed',
          'blocked',
          privateText,
        ].map((step) => ({ step, filename: privateText, detail: privateText })),
      },
      { name: privateText, state: 'asked', streams: [] },
    ],
    decisions: [{ user: privateText, at, app: privateText }],
  } as TitleVersions
  const report = read({ area: 'versions', data })
  assert.equal(report.pending, 1)
  assert.equal(report.pin, 'missing')
  assert.equal(report.menusNewestFirst.length, 5)
  assert.deepEqual(report.menusNewestFirst[0], {
    app: 'Moonfin',
    versions: 4,
    withTracks: 3,
    previousVersions: 12,
    remembered: 'missing',
    pending: true,
    incomplete: false,
    elapsedMs: 42,
  })
  assert.equal(report.menusNewestFirst[1].versions, 12)
  assert.equal(report.menusNewestFirst[1].previousVersions, null)
  assert.equal(report.menusNewestFirst[1].remembered, 'first')
  assert.equal(report.menusNewestFirst[1].incomplete, false)
  assert.equal(report.menusNewestFirst[2].pending, false)
  assert.equal(report.menusNewestFirst[2].incomplete, true)
  assert.equal(report.menusNewestFirst[2].previousVersions, 12)
  assert.equal(report.menusNewestFirst[3].app, null)
  assert.equal(report.menusNewestFirst[3].playback, undefined)
  assert.equal(report.menusNewestFirst[3].incomplete, false)
  assert.equal(report.menusNewestFirst[3].previousVersions, null)
  assert.equal(report.menusNewestFirst[3].remembered, null)
  assert.deepEqual(report.sources[0], {
    state: 'known',
    lookupMs: 0,
    offered: 1,
    hidden: 2,
    duplicates: 2,
    blocked: 1,
    failed: 1,
    other: 1,
  })
  assert.equal(report.sources[1].lookupMs, null)
  assert.deepEqual(
    read({ area: 'versions', data: { ...data, menus: undefined } }).menusNewestFirst,
    [],
  )
})

test('TV observations distinguish the app counter, visible choices and playback from the frozen server list', () => {
  const menu = {
    app: 'Moonfin',
    at,
    versions: 58,
    playback: { versions: 58, withTracks: 24, url: privateText },
    remembered: 'first' as const,
    withTracks: 5,
    pending: false,
    elapsedMs: 42,
  }
  const data = {
    pending: 0,
    pin: null,
    menus: [{ ...menu, app: 'Jellyfin for Android TV', versions: 6 }, menu],
    sources: [],
  }
  const report = sourceReport('0.179.0', { area: 'versions', data })
  const original = report.text()
  assert.equal(Object.hasOwn(JSON.parse(original), 'observedTV'), false)
  menu.versions = 12
  menu.playback.withTracks = 12
  assert.deepEqual(JSON.parse(original).menusNewestFirst[1].playback, {
    versions: 58,
    withTracks: 24,
  })
  assert.equal(original.includes(privateText), false)
  assert.equal(report.menus.find((row) => row.app === 'Moonfin')?.versions, 58)
  const observed = {
    app: 'Moonfin',
    counter: '58',
    visible: '24',
    remembered: 'first',
    play: 'other',
  }
  const preview = JSON.parse(report.text(observed))
  assert.deepEqual(preview.observedTV, { ...observed, counter: 58, visible: 24 })
  assert.deepEqual(preview.menusNewestFirst, JSON.parse(original).menusNewestFirst)
  assert.equal(report.text(), original)
})

test('a TV report accepts zero and unknown observations without sharing free text or assuming a server response', () => {
  const data = { pending: 0, pin: null, sources: [] }
  const report = sourceReport(undefined, { area: 'versions', data })
  const app = 'Jellyfin for Android TV'
  assert.deepEqual(JSON.parse(report.text({ app, visible: '0' })).observedTV, {
    app,
    counter: null,
    visible: 0,
    remembered: null,
    play: null,
  })
  assert.equal(report.text({ app: privateText }), report.text())
  for (const visible of [privateText, '1.2', '-1', '1e5', '0000001234', '']) {
    const text = report.text({
      app,
      visible,
      counter: privateText,
      remembered: privateText,
      play: privateText,
    })
    assert.doesNotMatch(text, /private|abcd|https:/)
    assert.deepEqual(JSON.parse(text).observedTV, {
      app,
      counter: null,
      visible: null,
      remembered: null,
      play: null,
    })
  }
})

test('addon reports drop free text and unknown codes and do not invent a response time', () => {
  const data = {
    name: privateText,
    id: privateText,
    owner: { name: privateText, id: privateText },
    enabled: true,
    requests: 9,
    failures: 2,
    failuresInRow: 2,
    requestFailures: [
      { request: 'stream', failure: 'timeout', count: 2, at },
      { request: privateText, failure: 'fictional', count: -1, at },
    ],
    failure: 'timeout',
    lastSuccessAt: at,
    catalogsWaitUntil: at,
    responseTime: 1400,
    backgroundPause: { reason: 'rate_limited', until: at },
    notices: [{ text: privateText }],
    refusals: [{ reason: privateText }],
    hour: [
      { origin: 'apps', requests: 3, failures: 0 },
      { origin: 'fictional', requests: 6, failures: 2 },
    ],
  } as AddonHealth
  const report = read({ area: 'addon', data })
  assert.deepEqual(report, {
    polyfin: '0.160.0',
    area: 'addon',
    enabled: true,
    requests: 9,
    failures: 2,
    consecutiveFailures: 2,
    requestFailures: [
      { request: 'stream', failure: 'timeout', count: 2 },
      { request: null, failure: null, count: null },
    ],
    failure: 'timeout',
    responseMs: 1400,
    catalogsWaiting: true,
    backgroundPause: 'rate_limited',
    refusals: 1,
    lastHour: [
      { origin: 'apps', requests: 3, failures: 0 },
      { origin: null, requests: 6, failures: 2 },
    ],
  })
  const bad = {
    ...data,
    requestFailures: undefined,
    lastSuccessAt: null,
    failure: privateText,
    failures: -1,
  }
  const unknown = read({ area: 'addon', data: bad })
  assert.equal(unknown.failure, null)
  assert.deepEqual(unknown.requestFailures, [])
  assert.equal(unknown.responseMs, null)
  assert.equal(unknown.failures, null)
})
