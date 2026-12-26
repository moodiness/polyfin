import assert from 'node:assert/strict'
import { test } from 'node:test'
import de from '../../i18n/de/settings.ts'
import en from '../../i18n/en/settings.ts'
import es from '../../i18n/es/settings.ts'
import fr from '../../i18n/fr/settings.ts'
import it from '../../i18n/it/settings.ts'
import ptBR from '../../i18n/pt-BR/settings.ts'
import { settingEntries } from './catalog.ts'

test('the Android range switch is searchable beside the source policy in each language', () => {
  const index = settingEntries.findIndex((entry) => entry.anchor === 'send-apps-to-source')
  assert.ok(index >= 0)
  const entry = settingEntries[index + 1]
  assert.equal(entry.section, 'playback')
  assert.equal(entry.setting, 'redirectAndroidRanges')
  for (const language of [de, en, es, fr, it, ptBR]) {
    const label = entry.label(language)
    assert.match(label, /Android TV/)
    assert.match(label, /Moonfin/)
    assert.ok(
      language.settings.redirectAndroidRangesHelp.includes(language.settings.sendAppsToSource),
    )
  }
})

test('the name of a criterion finds version order even before it is selected', () => {
  for (const language of [de, en, es, fr, it, ptBR]) {
    const { reliability } = language.settings.versionOrder.criteria
    const matches = settingEntries.filter((entry) =>
      entry.choices?.(language).includes(reliability),
    )
    assert.deepEqual(
      matches.map((entry) => `${entry.section}#${entry.anchor}`),
      ['versions#version-order'],
      reliability,
    )
  }
})
