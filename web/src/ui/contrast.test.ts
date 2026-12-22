import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const theme = readFileSync(new URL('../index.css', import.meta.url), 'utf8')

function color(name: string) {
  let hex = theme.match(new RegExp('--color-' + name + ': #([a-f0-9]+);'))?.[1]
  assert.ok(hex, name)
  if (hex.length === 3) hex = [...hex].map((c) => c + c).join('')
  return [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16))
}

function luminance(rgb: number[]) {
  const [r, g, b] = rgb
    .map((n) => n / 255)
    .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(light: number[], dark: number[]) {
  return (luminance(light) + 0.05) / (luminance(dark) + 0.05)
}

test('small action labels remain legible on hover, press and selection', () => {
  for (const fill of ['accent', 'accent-hover', 'accent-press']) {
    assert.ok(contrast(color('on-accent'), color(fill)) >= 4.5, fill)
  }
})

test('tinted badges retain text contrast on a raised row', () => {
  for (const tone of ['link', 'danger', 'ok', 'warn']) {
    const ink = color(tone)
    // 10% white over the room and a badge tinted with 14% of its text color.
    const tint = color('room').map((v, i) => (v * 0.9 + 255 * 0.1) * 0.86 + ink[i] * 0.14)
    assert.ok(contrast(ink, tint) >= 4.5, tone)
  }
})
