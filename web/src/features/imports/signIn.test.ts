import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { parseHTML } from 'linkedom'
import { act, createElement, StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { pending } from '../../test/pending.ts'
import { useImportReader, useLinkSignIn } from './signIn.ts'

// Exercise the real mutation observer, including what happens when its form disappears.
async function mount<T>(t: TestContext, hook: () => T) {
  const { window, document } = parseHTML('<main></main>')
  Object.assign(globalThis, { window, document, IS_REACT_ACT_ENVIRONMENT: true })
  const client = new QueryClient()
  const root = createRoot(document.querySelector('main')!)
  let current: T
  function Form() {
    current = hook()
    return null
  }
  const show = (visible = true) =>
    act(async () => {
      root.render(
        visible
          ? createElement(
              StrictMode,
              null,
              createElement(QueryClientProvider, { client }, createElement(Form)),
            )
          : null,
      )
    })
  t.after(async () => {
    await act(async () => root.unmount())
    client.clear()
  })
  await show()
  return { read: () => current, show }
}

test('editing the server drops its answer, even when the response arrives before the next request', async (t) => {
  const first = pending<string>()
  const requests: AbortSignal[] = []
  const opened: string[] = []
  const { read } = await mount(t, () =>
    useImportReader(
      (address: string, signal) => {
        requests.push(signal)
        return address === 'old' ? first.promise : Promise.resolve(address)
      },
      (address) => opened.push(address),
    ),
  )
  await act(async () => {
    read().submit('old')
    read().submit('old')
  })
  assert.equal(requests.length, 1)
  await act(async () => read().reset())
  assert.equal(requests[0].aborted, true)
  await act(async () => first.resolve('old'))
  assert.deepEqual(opened, [])
  await act(async () => read().submit('new'))
  assert.deepEqual(opened, ['new'])
})

test('changing the connection preference or leaving the app aborts a pending sign-in', async (t) => {
  let keep = false
  const opened: string[] = []
  const { read, show } = await mount(t, () =>
    useImportReader(
      (answer: Promise<string>) => answer,
      (address) => opened.push(address),
      keep,
    ),
  )
  const before = pending<string>()
  await act(async () => read().submit(before.promise))
  keep = true
  await show()
  await act(async () => before.resolve('wrong preference'))
  assert.deepEqual(opened, [])
  const late = pending<string>()
  await act(async () => read().submit(late.promise))
  await show(false)
  await show()
  await act(async () => late.resolve('old'))
  assert.deepEqual(opened, [])
  await act(async () => read().submit(Promise.resolve('current')))
  assert.deepEqual(opened, ['current'])
})

test('cancelling an approval aborts the poll and ignores a late sign-in', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const answer = pending<{ name: string }>()
  const requests: AbortSignal[] = []
  const opened: string[] = []
  const { read } = await mount(t, () =>
    useLinkSignIn(
      async () => ({ code: 'example' }),
      (signal) => {
        requests.push(signal)
        return answer.promise
      },
      (account) => opened.push(account.name),
      2000,
    ),
  )
  await act(async () => {
    read().begin()
  })
  await act(async () => t.mock.timers.tick(6000))
  assert.equal(requests.length, 1)
  await act(async () => read().clear())
  assert.equal(requests[0].aborted, true)
  await act(async () => answer.resolve({ name: 'late' }))
  await act(async () => t.mock.timers.tick(6000))
  assert.deepEqual(opened, [])
  assert.equal(requests.length, 1)
})

test('a failed approval can be retried, with one request per interval and one completed sign-in', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let starts = 0
  let polls = 0
  const opened: string[] = []
  const failure = new Error('expired')
  const { read, show } = await mount(t, () =>
    useLinkSignIn(
      async () => ({ code: ++starts }),
      async (): Promise<{ pending: true } | { name: string }> => {
        if (++polls === 1) throw failure
        if (polls === 2) return { pending: true }
        return { name: 'approved' }
      },
      (account) => opened.push(account.name),
      2000,
    ),
  )
  const tick = () => act(async () => t.mock.timers.tick(2000))
  await act(async () => {
    read().begin()
    read().begin()
  })
  assert.equal(starts, 1)
  await tick()
  assert.equal(read().failure, failure)
  assert.equal(read().link, null)
  await tick()
  assert.equal(polls, 1)
  await act(async () => read().begin())
  assert.equal(read().failure, null)
  await tick()
  assert.deepEqual(opened, [])
  await tick()
  await tick()
  await show(false)
  await show()
  await tick()
  assert.equal(starts, 2)
  assert.equal(polls, 3)
  assert.deepEqual(opened, ['approved'])
})
