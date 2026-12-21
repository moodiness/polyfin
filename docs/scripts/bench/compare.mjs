// Compare runs of the same workload on one machine. Reject incomplete
// runs before comparing timings, including an unresolved request (status 0).
import { isDeepStrictEqual } from 'node:util'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { percentile } from './replay.mjs'

const counters = [
  ['CPU seconds', 'cpuSeconds'],
  ['Peak RSS (MiB)', 'rssPeakMb'],
  ['Peak Go heap in use (MiB)', 'heapInusePeakMb'],
  ['Allocated (MiB)', 'allocatedMb'],
  ['Allocations', 'allocations'],
  ['PostgreSQL statements', 'sqlCalls'],
]

function valid(x) {
  return Number.isFinite(x) && x >= 0
}

function screens({ screens, results }) {
  const cases = new Map()
  for (const { name, waves } of screens) {
    const expected = new Set(waves.flat().map((r) => r.index))
    const { warm } = results.settled.screens[name]
    for (const run of warm) {
      const remaining = new Set(expected)
      for (const r of run.requests) {
        if (!remaining.delete(r.index) || !(r.status >= 200 && r.status < 300))
          throw new Error(`${name} request ${r.index} returned ${r.status} or repeated`)
      }
      if (remaining.size || !expected.size) throw new Error(`${name} missing requests`)
    }
    cases.set(
      name,
      warm.map((run) => run.ms),
    )
  }
  if (!cases.size || cases.size !== screens.length) throw new Error('missing or duplicate screens')
  return cases
}

function starts({ clients, rounds, samples }) {
  if (
    !Number.isInteger(clients) ||
    clients < 2 ||
    !Number.isInteger(rounds) ||
    rounds < 1 ||
    samples.length !== clients * rounds
  )
    throw new Error('incomplete playback rounds')
  return new Map([
    [`Play to first MiB (${clients} devices)`, samples.map((s) => s.ms)],
    ['↳ PlaybackInfo', samples.map((s) => s.info)],
    ['↳ First MiB', samples.map((s) => s.stream)],
  ])
}

function difference(before, after) {
  if (before === after) return '0%'
  if (!before) return '—'
  const percent = (after / before - 1) * 100
  if (Math.abs(percent) < 0.05) return '≈0%'
  return `${percent > 0 ? '+' : ''}${percent.toFixed(1)}%`
}

export function compare(base, candidate, basePlay, candidatePlay) {
  if (
    !base.seed.source ||
    !base.seed.seededAt ||
    !isDeepStrictEqual(base.seed, candidate.seed) ||
    !isDeepStrictEqual(base.screens, candidate.screens) ||
    basePlay.clients !== candidatePlay.clients
  )
    throw new Error('different seeds, screens or device counts')
  const rows = [
    '## Polyfin performance',
    '',
    'Base → candidate in milliseconds. One warm-up excluded from each series.',
    '',
    '| Operation | Samples | p50 | p95 | p99 | Δ p50 |',
    '| --- | ---: | ---: | ---: | ---: | ---: |',
  ]
  const failed = []
  function timings(before, after) {
    for (const [name, a] of before) {
      const b = after.get(name)
      if (!a.length || a.length !== b?.length || !a.every(valid) || !b.every(valid))
        throw new Error(`${name} has missing or invalid samples`)
      const pair = (p) => `${percentile(a, p).toFixed(1)} → ${percentile(b, p).toFixed(1)}`
      const x = percentile(a, 50)
      const y = percentile(b, 50)
      const slower = y > x * 1.25 && y - x >= 20
      if (slower) failed.push(name)
      rows.push(
        `| ${name} | ${a.length} | ${pair(50)} | ${pair(95)} | ${pair(99)} | ${difference(x, y)}${slower ? ' ⚠️' : ''} |`,
      )
    }
  }
  timings(screens(base), screens(candidate))
  timings(starts(basePlay), starts(candidatePlay))
  rows.push(
    '',
    'Warm screen phase, including warm-ups and background work.',
    '',
    '| Resource | Base | Candidate | Change |',
    '| --- | ---: | ---: | ---: |',
  )
  for (const [name, key] of counters) {
    const a = base.results.settled.process.warm[key]
    const b = candidate.results.settled.process.warm[key]
    if (!valid(a) || !valid(b)) throw new Error(`missing or invalid ${name}`)
    const format = (n) => n.toLocaleString('en-US', { maximumFractionDigits: 2 })
    rows.push(`| ${name} | ${format(a)} | ${format(b)} | ${difference(a, b)} |`)
  }
  rows.push(
    '',
    'A p50 increase above 25% and at least 20 ms fails the check. Playback measures direct delivery through the first MiB, before decoding.',
  )
  if (failed.length) rows.push('', `**Regression** in ${failed.join(', ')}.`)
  return { markdown: rows.join('\n'), failed }
}

if (import.meta.main) {
  const load = async (name) =>
    JSON.parse(await readFile(join(process.argv[2], `${name}.json`), 'utf8'))
  const { markdown, failed } = compare(
    await load('base'),
    await load('candidate'),
    await load('base-play'),
    await load('candidate-play'),
  )
  console.log(markdown)
  if (failed.length) process.exitCode = 1
}
