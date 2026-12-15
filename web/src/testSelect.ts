import { fireEvent } from '@testing-library/react'

/** Chooses `value` in a list of the page, as a user does: open it, click the choice. */
export function choose(control: HTMLElement, value: string) {
  fireEvent.click(control)
  const option = document.querySelector<HTMLElement>(`[role="option"][data-value="${CSS.escape(value)}"]`)
  if (!option) throw new Error(`No choice ${value}`)
  fireEvent.click(option)
}
