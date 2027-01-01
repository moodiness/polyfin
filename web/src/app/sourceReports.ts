import type { AddonHealth, GuideCoverage, IptvSource, TitleVersions } from '@/api'
import { measurement, releaseNumber } from './report.ts'

// Only known codes can leave the page. A provider can put an address,
// a token or a file name even in the text of a refusal or a label.
function code<const T extends string>(value: string | undefined, allowed: readonly T[]) {
  return allowed.find((known) => known === value) ?? null
}

export const tvApps = ['Moonfin', 'Jellyfin for Android TV'] as const
const positions = ['first', 'later', 'missing'] as const

export type TVObservation = {
  app: string
  counter?: string
  visible?: string
  remembered?: string
  play?: string
}

// Reject the whole input, including a pasted link that happens to contain digits.
export function tvCount(value?: string) {
  return typeof value === 'string' && /^\d{1,6}$/.test(value) ? Number(value) : null
}

function observation(tv: TVObservation) {
  const app = code(tv.app, tvApps)
  if (!app) return undefined
  return {
    app,
    counter: tvCount(tv.counter),
    visible: tvCount(tv.visible),
    remembered: code(tv.remembered, positions),
    play: code(tv.play, ['saved', 'other', 'none']),
  }
}

const addonFailures = [
  'unreachable',
  'timeout',
  'private_network',
  'rate_limited',
  'server_error',
  'http_error',
  'invalid_response',
]

const downloadErrors = [
  'unreachable',
  'private_network',
  'too_large',
  'malformed',
  'rate_limited',
  'file_unreadable',
  'file_refused',
  'channels_unreachable',
  'empty',
]

export type ReportData =
  | { area: 'guide'; data: GuideCoverage }
  | { area: 'iptv'; data: IptvSource; enabled: boolean }
  | { area: 'addon'; data: AddonHealth }
  | { area: 'versions'; data: Pick<TitleVersions, 'pending' | 'pin' | 'menus' | 'sources'> }

function playbackCounts(counts?: { versions: number; withTracks: number }) {
  const versions = measurement(counts?.versions)
  const withTracks = measurement(counts?.withTracks)
  if (versions === null || withTracks === null || withTracks > versions) return
  return { versions, withTracks }
}

function details(input: ReportData) {
  switch (input.area) {
    case 'guide': {
      const c = input.data
      return {
        channels: measurement(c.channels),
        mapped: measurement(c.mapped),
        manual: measurement(c.manual),
        onGuide: measurement(c.onGuide),
        onOtherGuide: measurement(c.onOtherGuide),
        gapBeforeNext: measurement(c.gapBeforeNext),
        noNext: measurement(c.noNext),
        manualGaps: measurement(c.manualGaps),
        manualMissingIds: measurement(c.manualMissingIds),
        replayGaps: measurement(c.replayGaps),
        channelListIncomplete: c.channelListIncomplete === true ? true : undefined,
        profile: c.profile
          ? {
              channels: measurement(c.profile.channels),
              mapped: measurement(c.profile.mapped),
              onNow: measurement(c.profile.onNow),
            }
          : undefined,
        guides: c.guides.map((g) => ({
          channels: measurement(g.channels),
          programmes: measurement(g.programmes),
          fetched: g.fetched === true,
          failures: measurement(g.failures),
          error: code(g.error, downloadErrors),
        })),
      }
    }
    case 'iptv': {
      const s = input.data
      return {
        enabled: input.enabled === true,
        liveTv: s.options.liveTv === true,
        fetched: s.fetchedAt != null,
        failures: measurement(s.failures),
        error: code(s.error, downloadErrors),
        entries: measurement(s.channels),
        channels: measurement(s.lineup.channels),
        shown: measurement(s.lineup.shownChannels),
        mapped: measurement(s.lineup.mapped),
        archived: measurement(s.lineup.archived),
      }
    }
    case 'addon': {
      const a = input.data
      return {
        enabled: a.enabled === true,
        requests: measurement(a.requests),
        failures: measurement(a.failures),
        consecutiveFailures: measurement(a.failuresInRow),
        failure: code(a.failure, addonFailures),
        requestFailures: (a.requestFailures ?? []).map((f) => ({
          request: code(f.request, [
            'manifest',
            'search',
            'catalog',
            'meta',
            'stream',
            'subtitles',
            'album',
            'artist',
            'playlist',
            'other',
          ]),
          failure: code(f.failure, addonFailures),
          count: measurement(f.count),
        })),
        responseMs: a.requests > 0 && a.lastSuccessAt ? measurement(a.responseTime) : null,
        catalogsWaiting: a.catalogsWaitUntil != null,
        backgroundPause: code(a.backgroundPause?.reason, ['rate_limited', 'timeout']),
        refusals: a.refusals.length,
        lastHour: a.hour.map((row) => ({
          origin: code(row.origin, [
            'apps',
            'preload',
            'watchlists',
            'catalogs',
            'ratings',
            'refresh',
            'imports',
            'descriptions',
            'other',
          ]),
          requests: measurement(row.requests),
          failures: measurement(row.failures),
        })),
      }
    }
    case 'versions': {
      const v = input.data
      return {
        pending: measurement(v.pending),
        pin: v.pin ? (v.pin.missing ? 'missing' : 'active') : null,
        // A TV response records what the server sent, before app filtering.
        menusNewestFirst: (v.menus ?? []).slice(0, 5).map((menu) => ({
          app: code(menu.app, tvApps),
          versions: measurement(menu.versions),
          withTracks: measurement(menu.withTracks),
          playback: playbackCounts(menu.playback),
          previousVersions: measurement(menu.previousVersions),
          remembered: code(menu.remembered, positions),
          pending: menu.pending === true,
          incomplete: menu.incomplete === true,
          elapsedMs: measurement(menu.elapsedMs),
        })),
        sources: v.sources.map((s) => {
          // Count outcomes, never send a list of files or provider labels.
          const counts = { offered: 0, hidden: 0, duplicates: 0, blocked: 0, failed: 0, other: 0 }
          for (const stream of s.streams) {
            switch (stream.step) {
              case 'offered':
                counts.offered++
                break
              case 'group':
              case 'hidden':
                counts.hidden++
                break
              case 'mirror':
              case 'duplicate':
                counts.duplicates++
                break
              case 'blocked':
                counts.blocked++
                break
              case 'failed':
                counts.failed++
                break
              default:
                counts.other++
            }
          }
          return {
            state: code(s.state, ['known', 'stale', 'asked', 'failed']),
            lookupMs: measurement(s.lookupMs),
            ...counts,
          }
        }),
      }
    }
  }
}

export function sourceReport(version: string | undefined, input: ReportData) {
  // Freeze the counts once, before a poll or an edit changes what is on screen.
  const polyfin = releaseNumber(version)
  const { area } = input
  const snapshot = details(input)
  return {
    menus: snapshot.menusNewestFirst ?? [],
    text(tv?: TVObservation) {
      const observedTV = area === 'versions' && tv ? observation(tv) : undefined
      return JSON.stringify({ polyfin, area, observedTV, ...snapshot }, null, 2)
    },
  }
}
