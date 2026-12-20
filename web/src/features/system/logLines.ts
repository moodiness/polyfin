import type { LogCursor, LogPage } from '@/api'

const levelRank = { DEBUG: 0, INFO: 1, WARN: 2, ERROR: 3 } as const
export type Level = keyof typeof levelRank

/**
 * A line of the log: its time, its level, its text, which the search reads, and that text as its
 * message and its other keys.
 */
export type Line = {
  seq: number
  time: string
  level: Level
  text: string
  message: string
  fields: [string, string][]
}

/** Sequence numbers start over with the server, even if a long pause hid the restart. */
export function readLogPage(previous: LogCursor, page: LogPage) {
  const restarted =
    page.next < previous.next ||
    (previous.instance !== undefined &&
      page.instance !== undefined &&
      previous.instance !== page.instance)
  const first = page.next - page.lines.length
  // Use one formatter per batch so a new batch picks up a change of time zone.
  let clock: Intl.DateTimeFormat | undefined
  let second = NaN
  let label = ''
  function format(date: Date) {
    const at = Math.floor(date.getTime() / 1000)
    if (at !== second) {
      clock ??= new Intl.DateTimeFormat([], {
        hour12: false,
        hour: 'numeric',
        minute: 'numeric',
        second: 'numeric',
      })
      label = clock.format(date)
      second = at
    }
    return label
  }
  const added = page.lines.map((line, i) => parse(line, first + i, format))
  return { restarted, added }
}

/** Only the newest matches are shown. Keep the folded text while a line is in memory. */
export function logFilter(language: string) {
  const folded = new WeakMap<Line, string>()
  return (lines: Line[], level: Level, query: string, limit: number) => {
    if (limit <= 0) return []
    const minimum = levelRank[level]
    const needle = query.trim().toLocaleLowerCase(language)
    if (!needle && minimum === 0) return lines.slice(-limit)
    const shown: Line[] = []
    for (let i = lines.length - 1; i >= 0 && shown.length < limit; i--) {
      const line = lines[i]
      if (levelRank[line.level] < minimum) continue
      if (needle) {
        let text = folded.get(line)
        if (text === undefined) {
          text = line.text.toLocaleLowerCase(language)
          folded.set(line, text)
        }
        if (!text.includes(needle)) continue
      }
      shown.push(line)
    }
    return shown.reverse()
  }
}

/** Splits a line of Polyfin's text log into its time, its level and the rest. */
function parse(raw: string, seq: number, format: (date: Date) => string): Line {
  let rest = raw
  let time = ''
  const timeMatch = /^time=(\S+)\s*/.exec(rest)
  if (timeMatch) {
    const date = new Date(timeMatch[1])
    time = Number.isNaN(date.getTime()) ? '' : format(date)
    rest = rest.slice(timeMatch[0].length)
  }
  let level: Level = 'INFO'
  const levelMatch = /^level=(DEBUG|INFO|WARN|ERROR)\S*\s*/.exec(rest)
  if (levelMatch) {
    level = levelMatch[1] as Level
    rest = rest.slice(levelMatch[0].length)
  }
  return { seq, time, level, text: rest, ...splitFields(rest) }
}

/** One `key=value` of logfmt, the value bare or quoted as Go quotes it. */
const logfmtPair = /([^\s="]+)=("(?:[^"\\]|\\.)*"|[^\s"]*)\s*/y

/**
 * Splits the logfmt of a line into its message, `msg`, and its other keys in their order. A line
 * that is not logfmt, or has no message, is all message.
 */
function splitFields(text: string): Pick<Line, 'message' | 'fields'> {
  const fields: [string, string][] = []
  let message: string | undefined
  for (let at = 0; at < text.length; at = logfmtPair.lastIndex) {
    logfmtPair.lastIndex = at
    const match = logfmtPair.exec(text)
    if (match === null) return { message: text, fields: [] }
    const value = unquote(match[2])
    if (match[1] === 'msg' && message === undefined) message = value
    else fields.push([match[1], value])
  }
  return message === undefined ? { message: text, fields: [] } : { message, fields }
}

/** A logfmt value without its quotes and escapes; one JSON does not read keeps its escapes. */
function unquote(value: string): string {
  if (!value.startsWith('"')) return value
  try {
    return JSON.parse(value) as string
  } catch {
    return value.slice(1, -1)
  }
}
