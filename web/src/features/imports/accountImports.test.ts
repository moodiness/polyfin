import assert from 'node:assert/strict'
import { test } from 'node:test'
import { QueryClient } from '@tanstack/react-query'
import { pending } from '../../test/pending.ts'
import { accountImports } from './accountImports.ts'

type Status = { enabled: boolean; import: { id: string } | null }
const idle: Status = { enabled: true, import: null }

test('a late import response cannot enter the next account or recreate the signed-out cache', async () => {
  const client = new QueryClient()
  for (const kind of ['server-import', 'app-import']) {
    const alice = accountImports<Status>(client, ['account', kind], 'alice')
    client.setQueryData(alice.queryKey, idle)
    const response = pending<{ id: string }>()
    const delivery = response.promise.then(alice.onStarted)
    client.removeQueries()
    const bob = accountImports<Status>(client, ['account', kind], 'bob')
    client.setQueryData(bob.queryKey, idle)
    response.resolve({ id: 'alice-import' })
    await delivery
    assert.deepEqual(client.getQueryData(bob.queryKey), idle)
    assert.equal(client.getQueryData(alice.queryKey), undefined)
  }
  client.clear()
})

test('a status read from before startup cannot overwrite the running import', async () => {
  const client = new QueryClient()
  const { queryKey, onStarted } = accountImports<Status>(client, ['account', 'app-import'], 'alice')
  client.setQueryData(queryKey, idle)
  const previous = pending<Status>()
  let request: AbortSignal | undefined
  const refresh = client.fetchQuery({
    queryKey,
    queryFn: ({ signal }) => {
      request = signal
      return previous.promise
    },
  })
  onStarted({ id: 'running' })
  assert.equal(request?.aborted, true)
  previous.resolve(idle)
  await refresh
  assert.deepEqual(client.getQueryData(queryKey), { enabled: true, import: { id: 'running' } })
  client.clear()
})
