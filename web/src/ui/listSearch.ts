import { searchable } from './cx.ts'

/** Keep the original indices for selection, including disabled rows in the displayed list. */
export function optionSearch(options: readonly { label: string; disabled?: boolean }[]) {
  // Only fold labels once someone searches. Opening the list needs no search index.
  let labels: string[] | undefined
  return (text: string) => {
    const needle = searchable(text.trim())
    if (needle) labels ??= options.map((option) => searchable(option.label))
    const shown: number[] = []
    const usable: number[] = []
    let prefix = -1
    for (let i = 0; i < options.length; i++) {
      const label = labels?.[i]
      if (needle && !label?.includes(needle)) continue
      shown.push(i)
      if (options[i].disabled) continue
      usable.push(i)
      if (prefix < 0 && label?.startsWith(needle)) prefix = i
    }
    return { shown, usable, best: prefix < 0 ? (usable[0] ?? -1) : prefix }
  }
}

/** Suggestions that start with the query come first. Preserve the order within each group. */
export function matchingSuggestions(suggestions: readonly string[], text: string) {
  const needle = searchable(text.trim())
  if (!needle) return suggestions
  const starts: string[] = []
  const rest: string[] = []
  for (const suggestion of suggestions) {
    const at = searchable(suggestion).indexOf(needle)
    if (at === 0) starts.push(suggestion)
    else if (at > 0) rest.push(suggestion)
  }
  return starts.concat(rest)
}
