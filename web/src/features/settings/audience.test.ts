import assert from 'node:assert/strict'
import { test } from 'node:test'
import { audienceNames, audienceSearch } from './audience.ts'

test('message search preserves the selected-first order, locale and ties across edits', () => {
  const users = ['Émile', 'Zoe', 'Ana', 'André', 'Ana', 'João', 'Émilie', 'Straße'].map(
    (name, i) => ({ id: String(i), name }),
  )
  const original = [...users]
  for (const language of ['en', 'fr', 'es', 'it', 'pt-BR', 'de']) {
    const find = audienceSearch(users, language)
    for (const chosen of [[], ['2', '4', '0'], ['4', '1', 'missing']]) {
      for (const query of ['', '  ANA ', ' ÉM', 'e', 'Ã', 'ß', 'absent']) {
        const { found, selected } = find(query, chosen)
        const needle = query.trim().toLocaleLowerCase(language)
        const expected = users
          .filter((user) => user.name.toLocaleLowerCase(language).includes(needle))
          .sort(
            (a, b) =>
              Number(chosen.includes(b.id)) - Number(chosen.includes(a.id)) ||
              a.name.localeCompare(b.name, language),
          )
        assert.deepEqual(found, expected)
        assert.deepEqual(selected, new Set(chosen))
      }
    }
  }
  assert.deepEqual(users, original)
})

test('message and pre-roll recipients keep their requested order, missing entries and repeats', () => {
  const names = audienceNames([
    { id: 'a', name: 'Ana' },
    { id: 'b', name: 'Bob' },
  ])
  assert.deepEqual(names(['b', 'gone', 'a', 'b'], '?'), ['Bob', '?', 'Ana', 'Bob'])
  assert.deepEqual(audienceNames(undefined)(['a'], '?'), ['?'])
})
