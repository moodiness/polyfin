type Recipient = { id: string; name: string }

/** Resolve the recipients of every message or pre-roll rule from the same directory. */
export function audienceNames(entries: readonly Recipient[] | undefined) {
  const names = new Map(entries?.map(({ id, name }) => [id, name]))
  return (ids: readonly string[], missing: string) => ids.map((id) => names.get(id) ?? missing)
}

/**
 * Alphabetize and normalize names when the directory or language changes. A search or
 * checkbox edit only needs to split the matching rows into selected and remaining users.
 */
export function audienceSearch<T extends Recipient>(users: readonly T[], language: string) {
  const compare = new Intl.Collator(language).compare
  const directory = users
    .map((user) => ({ user, name: user.name.toLocaleLowerCase(language) }))
    .sort((a, b) => compare(a.user.name, b.user.name))

  return (search: string, chosen: readonly string[]) => {
    const needle = search.trim().toLocaleLowerCase(language)
    const selected = new Set(chosen)
    const first: T[] = []
    const rest: T[] = []
    for (const { user, name } of directory) {
      if (!name.includes(needle)) continue
      if (selected.has(user.id)) first.push(user)
      else rest.push(user)
    }
    return { found: first.concat(rest), selected }
  }
}
