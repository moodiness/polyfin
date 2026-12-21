import assert from 'node:assert/strict'
import { test } from 'node:test'
import de from '../../i18n/de/settings.ts'
import en from '../../i18n/en/settings.ts'
import es from '../../i18n/es/settings.ts'
import fr from '../../i18n/fr/settings.ts'
import it from '../../i18n/it/settings.ts'
import ptBR from '../../i18n/pt-BR/settings.ts'
import { settingEntries } from './catalog.ts'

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
