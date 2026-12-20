import assert from 'node:assert/strict'
import { test } from 'node:test'
import { watchRestart } from './restartWatch.ts'

function pending() {
  let resolve!: (ready: boolean) => void
  const promise = new Promise<boolean>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

test('slow readiness checks never overlap and a restart completes only once', async (t) => {
  t.mock.timers.enable({ apis: ['Date', 'setInterval', 'setTimeout'] })
  const first = pending()
  const answers: (boolean | undefined)[] = []
  let probes = 0
  const stop = watchRestart(
    () => (++probes === 1 ? first.promise : Promise.resolve(true)),
    (ready) => {
      answers.push(ready)
      return ready === true
    },
  )
  t.mock.timers.tick(6000)
  assert.equal(probes, 1)
  first.resolve(false)
  await new Promise(setImmediate)
  t.mock.timers.tick(2000)
  await new Promise(setImmediate)
  t.mock.timers.tick(6000)
  assert.equal(probes, 2)
  assert.deepEqual(answers, [false, true])
  stop()
})

test('leaving the page aborts the request and ignores its late answer', async (t) => {
  t.mock.timers.enable({ apis: ['setInterval', 'setTimeout'] })
  const request = pending()
  let signal: AbortSignal | undefined
  let observations = 0
  const stop = watchRestart(
    (s) => {
      signal = s
      return request.promise
    },
    () => ++observations > 0,
  )
  t.mock.timers.tick(2000)
  stop()
  assert.equal(signal?.aborted, true)
  request.resolve(true)
  await new Promise(setImmediate)
  assert.equal(observations, 0)
})

test('a timed-out probe counts as no answer and the next check can finish', async (t) => {
  t.mock.timers.enable({ apis: ['Date', 'setInterval', 'setTimeout'] })
  const answers: (boolean | undefined)[] = []
  const stop = watchRestart(
    (signal) => {
      if (answers.length) return Promise.resolve(true)
      return new Promise<boolean>((_, reject) => {
        signal.addEventListener('abort', () => reject(signal.reason))
      })
    },
    (ready) => {
      answers.push(ready)
      return ready === true
    },
  )
  t.mock.timers.tick(2000)
  t.mock.timers.tick(10_000)
  await new Promise(setImmediate)
  assert.deepEqual(answers, [undefined])
  t.mock.timers.tick(2000)
  await new Promise(setImmediate)
  assert.deepEqual(answers, [undefined, true])
  stop()
})
