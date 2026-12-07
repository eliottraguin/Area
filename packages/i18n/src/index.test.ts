import { expect, test } from 'vitest'
import { createI18n, pickLanguage } from './index'

test('picks the first supported language', () => {
  expect(pickLanguage(['fr-CA', 'en'])).toBe('fr')
  expect(pickLanguage(['de-DE', 'en-GB', 'fr'])).toBe('en')
  expect(pickLanguage(['de'])).toBe('en')
  expect(pickLanguage([])).toBe('en')
})

test('translates as soon as it is created and after a switch', async () => {
  const i18n = createI18n('fr')
  expect(i18n.t('errors.http', { status: 503 })).toBe('Le serveur a répondu avec une erreur (503).')
  await i18n.changeLanguage('en')
  expect(i18n.t('errors.http', { status: 503 })).toBe('The server answered with an error (503).')
})
