import assert from 'node:assert/strict'
import { test } from 'node:test'
import { channelChanges, currentPreview } from './channelBulk.ts'

test('a keyword change applies to exactly the category that was counted', () => {
  const selector = { q: 'news', inCategory: 'local' }
  const preview = { selector, matched: 4 }
  assert.equal(currentPreview(undefined, selector), undefined)
  assert.equal(currentPreview(preview, { ...selector }), preview)
  // The channels filter can change while the count is under way or after it returns.
  assert.equal(currentPreview(preview, { q: 'news' }), undefined)
  assert.equal(currentPreview(preview, { q: 'news', inCategory: 'sports' }), undefined)
  assert.equal(currentPreview(preview, { q: 'sport', inCategory: 'local' }), undefined)
  const all = { selector: { q: 'news' }, matched: 0 }
  assert.equal(currentPreview(all, selector), undefined)
  assert.equal(currentPreview(all, { q: 'news' }), all)
})

test('showing or hiding channels in apps leaves their enabled setting alone', () => {
  assert.deepEqual(channelChanges.turnOn, { enabled: true })
  assert.deepEqual(channelChanges.turnOff, { enabled: false })
  assert.deepEqual(channelChanges.showInApps, { showInApps: true })
  assert.deepEqual(channelChanges.hideFromApps, { showInApps: false })
})
