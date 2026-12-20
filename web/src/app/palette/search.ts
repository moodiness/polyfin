import { searchable } from '../../ui/cx.ts'
import { paletteGroups, type PaletteEntry } from './registry.ts'

/** When browsing, show all pages and the first few entries of each other group. */
const browseLimit = 6
const searchLimit = 8

type Indexed = { entry: PaletteEntry; label: string; text: string }

/** Build the search text once per set of entries, in the order the sources supplied them. */
export function paletteSearch(entries: readonly PaletteEntry[]) {
  const groups = new Map(paletteGroups.map((group) => [group, [] as Indexed[]]))
  const seen = new Set<string>()
  for (const entry of entries) {
    // A setting can have the same label as its section on the same page.
    const key = `${entry.group}\n${entry.label}\n${entry.to.split('#', 1)[0]}`
    if (seen.has(key)) continue
    seen.add(key)
    const label = searchable(entry.label)
    const text = [label, searchable(entry.hint ?? ''), ...(entry.keywords ?? []).map(searchable)]
    groups.get(entry.group)!.push({ entry, label, text: text.join(' ') })
  }
  return (query: string) => {
    const words = searchable(query.trim()).split(/\s+/).filter(Boolean)
    return paletteGroups.flatMap((group) => {
      const all = groups.get(group)!
      const entries =
        words.length === 0
          ? all.slice(0, group === 'pages' ? Infinity : browseLimit).map(({ entry }) => entry)
          : matches(all, words)
      return entries.length ? [{ group, entries }] : []
    })
  }
}

/** Keep ties in source order. Once the first tier fills, no later entry can displace it. */
function matches(all: readonly Indexed[], words: readonly string[]) {
  const starts: PaletteEntry[] = []
  const labels: PaletteEntry[] = []
  const hints: PaletteEntry[] = []
  for (const { entry, label, text } of all) {
    if (!words.every((word) => text.includes(word))) continue
    if (label.startsWith(words[0])) {
      starts.push(entry)
      if (starts.length === searchLimit) return starts
    } else if (words.every((word) => label.includes(word))) {
      if (labels.length < searchLimit) labels.push(entry)
    } else if (hints.length < searchLimit) {
      hints.push(entry)
    }
  }
  return starts.concat(labels, hints).slice(0, searchLimit)
}
