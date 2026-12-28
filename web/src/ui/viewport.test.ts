import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { visibleArea, watchViewport } from './viewport.ts'

test('a keyboard can cover the bottom of the window or resize the window itself', () => {
  const view = { height: 325, offsetTop: 0, scale: 1 }
  assert.deepEqual(visibleArea(844, view), { top: 0, bottom: 519, height: 325 })
  assert.deepEqual(visibleArea(325, view), { top: 0, bottom: 0, height: 325 })
  assert.deepEqual(visibleArea(844, { ...view, offsetTop: 64 }), {
    top: 64,
    bottom: 455,
    height: 325,
  })
})

test('temporary viewport sizes during rotation cannot move a panel off screen', () => {
  const view = { height: 210, offsetTop: 180, scale: 1 }
  assert.deepEqual(visibleArea(320, view), { top: 110, bottom: 0, height: 210 })
  assert.deepEqual(visibleArea(320, { ...view, offsetTop: -4 }), {
    top: 0,
    bottom: 110,
    height: 210,
  })
  assert.deepEqual(visibleArea(180, view), { top: 0, bottom: 0, height: 180 })
})

test('zooming in or losing the visual viewport leaves the full layout available', () => {
  const full = { top: 0, bottom: 0, height: 568 }
  assert.deepEqual(visibleArea(568, { height: 284, offsetTop: 42, scale: 2 }), full)
  assert.deepEqual(visibleArea(568, { height: 0, offsetTop: 0, scale: 1 }), full)
  assert.deepEqual(visibleArea(568, null), full)
})

test('a pan only repositions the bar and closing a panel stops its listeners', (t) => {
  const view = Object.assign(new EventTarget(), { height: 844, offsetTop: 0, scale: 1 })
  const page = Object.assign(new EventTarget(), {
    innerWidth: 390,
    innerHeight: 844,
    visualViewport: view,
  })
  Object.defineProperty(globalThis, 'window', { value: page, configurable: true })
  t.after(() => Reflect.deleteProperty(globalThis, 'window'))
  const changes: string[] = []
  const stop = watchViewport(({ bottom }, change) => changes.push(`${change} ${bottom}`))
  view.height = 320
  view.dispatchEvent(new Event('resize'))
  page.dispatchEvent(new Event('resize'))
  view.offsetTop = 90
  view.dispatchEvent(new Event('scroll'))
  page.innerWidth = 667
  page.innerHeight = 320
  page.dispatchEvent(new Event('resize'))
  stop()
  view.height = 200
  view.dispatchEvent(new Event('resize'))
  view.dispatchEvent(new Event('scroll'))
  page.dispatchEvent(new Event('resize'))
  assert.deepEqual(changes, ['layout 0', 'height 524', 'pan 434', 'layout 0'])
})
