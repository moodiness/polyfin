import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pageReport, releaseNumber } from './report.ts'

test('page reports exclude raw error strings, URLs, paths and custom build names', () => {
  const confidential = 'https://private.invalid/api?token=secret'
  const error = new TypeError(confidential)
  error.stack = '/Users/member/file.ts:42 ' + confidential
  error.name = confidential
  assert.deepEqual(JSON.parse(pageReport(confidential, error, false)), {
    polyfin: 'unknown',
    area: 'admin',
    error: 'type',
  })
  assert.equal(JSON.parse(pageReport('0.129.0', confidential, false, 504)).error, 'http-504')
  assert.equal(JSON.parse(pageReport('0.129.0', error, true)).error, 'update')
  assert.equal(releaseNumber('v0.129.0-dev'), 'v0.129.0-dev')
  assert.equal(releaseNumber('v0.129.0-dev?private'), 'unknown')
})
