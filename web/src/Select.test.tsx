import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import Select from './Select'

afterEach(cleanup)

const groups = [
  { label: 'Gmail', choices: [{ value: 'gmail/received', label: 'A mail is received' }] },
  {
    label: 'GitHub',
    choices: [
      { value: 'github/create', label: 'Create an issue' },
      { value: 'github/comment', label: 'Comment an issue' },
    ],
  },
]

function renderSelect(value = '') {
  const onChange = vi.fn()
  render(
    <>
      <label htmlFor="pick">Pick</label>
      <Select
        id="pick"
        value={value}
        onChange={onChange}
        choices={[{ value: '', label: 'Choose…' }]}
        groups={groups}
      />
    </>,
  )
  return { onChange, box: screen.getByRole('combobox', { name: 'Pick' }) }
}

test('opens on a click, groups the choices by service and chooses one', () => {
  const { onChange, box } = renderSelect()
  expect(box.textContent).toBe('Choose…')
  expect(screen.queryByRole('listbox')).toBeNull()

  fireEvent.click(box)
  expect(box.getAttribute('aria-expanded')).toBe('true')
  expect(screen.getByRole('group', { name: 'GitHub' })).toBeDefined()
  fireEvent.click(screen.getByRole('option', { name: 'Create an issue' }))

  expect(onChange).toHaveBeenCalledWith('github/create')
  expect(screen.queryByRole('listbox')).toBeNull()
})

test('moves with the arrow keys, chooses with Enter and closes with Escape', () => {
  const { onChange, box } = renderSelect()
  box.focus()
  fireEvent.keyDown(box, { key: 'ArrowDown' })
  expect(screen.getByRole('listbox')).toBeDefined()
  fireEvent.keyDown(box, { key: 'ArrowDown' })
  fireEvent.keyDown(box, { key: 'ArrowDown' })
  fireEvent.keyDown(box, { key: 'Enter' })
  expect(onChange).toHaveBeenCalledWith('github/create')

  fireEvent.keyDown(box, { key: 'ArrowDown' })
  fireEvent.keyDown(box, { key: 'Escape' })
  expect(screen.queryByRole('listbox')).toBeNull()
  expect(onChange).toHaveBeenCalledTimes(1)
})

test('goes to the first and the last choice with Home and End', () => {
  const { onChange, box } = renderSelect()
  fireEvent.keyDown(box, { key: 'ArrowDown' })
  fireEvent.keyDown(box, { key: 'End' })
  fireEvent.keyDown(box, { key: 'Enter' })
  expect(onChange).toHaveBeenLastCalledWith('github/comment')
})

test('finds a choice by the start of its text, closed or open', () => {
  const { onChange, box } = renderSelect()
  fireEvent.keyDown(box, { key: 'c' })
  fireEvent.keyDown(box, { key: 'r' })
  expect(onChange).toHaveBeenLastCalledWith('github/create')
})

test('closes when the user clicks elsewhere', () => {
  const { box } = renderSelect()
  fireEvent.click(box)
  fireEvent.mouseDown(document.body)
  expect(screen.queryByRole('listbox')).toBeNull()
})

test('shows the chosen text and marks it in the list', () => {
  const { box } = renderSelect('github/comment')
  expect(box.textContent).toBe('Comment an issue')
  fireEvent.click(box)
  expect(screen.getByRole('option', { name: 'Comment an issue' }).getAttribute('aria-selected')).toBe('true')
})
