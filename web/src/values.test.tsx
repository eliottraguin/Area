import { expect, test } from 'vitest'
import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { createI18n, I18nextProvider, type Language } from '@area/i18n'
import { useStepName } from './values'

const stepNames = (language: Language) =>
  renderHook(() => useStepName(), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <I18nextProvider i18n={createI18n(language)}>{children}</I18nextProvider>
    ),
  }).result.current

test('names the steps in the language of the page, and leaves other identifiers alone', () => {
  const fr = stepNames('fr')
  expect([fr('step1'), fr('then2'), fr('else3')]).toEqual(['1', '2, si vrai', '3, si faux'])
  const en = stepNames('en')
  expect([en('step1'), en('then2'), en('else3')]).toEqual(['1', '2, if true', '3, if false'])
  expect(en('trigger')).toBe('trigger')
  expect(en('mail')).toBe('mail')
})
