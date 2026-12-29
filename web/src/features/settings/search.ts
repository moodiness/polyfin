import { searchable } from '../../ui/cx.ts'
import type { RangeOf, SettingEntry } from './catalog.ts'

export function searchTerms(query: string, root?: string) {
  const folded = searchable(query).trim()
  // A pasted address is only a way to name a row. Never follow its host or path.
  const link = folded.match(
    /^(?:(?:https?:\/\/[^/?#\s]+)?(?:\/admin)?\/settings\/[\w-]+)?(#[\w-]+)$/,
  )
  if (link) return [link[1]!]
  const parts = folded.split(/[›→>]|(?<!\S)\/(?!\S)/).map((part) => part.trim())
  if (parts.length > 1 && root && parts[0] === searchable(root)) parts.shift()
  return [...new Set(parts.join(' ').split(/\s+/).filter(Boolean))]
}

/** Index translated descriptions and choices once. Saved values never enter the index. */
export function settingsSearch(
  entries: readonly SettingEntry[],
  text: Parameters<SettingEntry['label']>[0],
  range: RangeOf,
  sectionName: (id: SettingEntry['section']) => string,
) {
  const index = entries.map((entry) => {
    const label = entry.label(text)
    const name = searchable(label)
    const help = entry.help?.(text, range) ?? ''
    const choices = (entry.choices?.(text) ?? []).map((value) => ({
      value,
      key: searchable(value),
    }))
    const terms = [
      name,
      ...(entry.keywords ?? []).map(searchable),
      ...choices.map((c) => c.key),
    ].join(' ')
    const all = [terms, searchable(sectionName(entry.section)), searchable(help)].join(' ')
    return { entry, label, name, help, choices, terms, all }
  })

  return (words: readonly string[]) => {
    if (!words.length) return []
    const phrase = words.join(' ')
    const containsAll = (value: string) => words.every((word) => value.includes(word))
    return index
      .filter(({ entry, all }) =>
        phrase.startsWith('#') ? phrase === '#' + entry.anchor : containsAll(all),
      )
      .map(({ entry, label, name, help, choices, terms }) => {
        // A common word may occur in several choices. Show the closest match even
        // when part of the query refers to the section.
        let choice: string | undefined
        let best = 0
        for (const { key, value } of choices) {
          const score = words.filter((word) => key.includes(word)).length
          if (score > best) {
            choice = value
            best = score
          }
        }
        // Keep section and form order among matches of the same kind.
        const rank = name === phrase ? 0 : containsAll(name) ? 1 : containsAll(terms) ? 2 : 3
        return { entry, label, rank, excerpt: choice ?? excerpt(help, words) }
      })
      .sort((a, b) => a.rank - b.rank)
  }
}

/** Merge overlapping terms before marking them in the original spelling. */
export function matchesIn(text: string, words: readonly string[]) {
  const folded = searchable(text)
  const ranges: [number, number][] = []
  for (const word of words) {
    if (!word) continue
    for (let i = folded.indexOf(word); i !== -1; i = folded.indexOf(word, i + 1)) {
      ranges.push([i, i + word.length])
    }
  }
  if (!ranges.length) return ranges

  // Most labels fold in place. A decomposed accent belongs to the preceding letter.
  const offsets: number[] = []
  if (folded.length !== text.length) {
    for (const match of text.matchAll(/\P{M}\p{M}*/gu)) {
      const length = searchable(match[0]).length
      for (let i = 0; i < length; i++) offsets.push(match.index)
    }
    offsets.push(text.length)
  }
  const found: [number, number][] = []
  for (const [from, to] of ranges.sort((a, b) => a[0] - b[0])) {
    const start = offsets[from] ?? from
    const end = offsets[to] ?? to
    const last = found.at(-1)
    if (last && start < last[1]) last[1] = Math.max(last[1], end)
    else found.push([start, end])
  }
  return found
}

/** Start the excerpt at a word boundary up to 48 characters before the first match. */
function excerpt(help: string, words: readonly string[]) {
  const first = matchesIn(help, words)[0]
  if (!first) return undefined
  const start = first[0] - 48
  if (start <= 0) return help
  const space = help.indexOf(' ', start)
  return `…${help.slice(space === -1 || space >= first[0] ? start : space + 1)}`
}
