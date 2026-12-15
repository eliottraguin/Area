import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import './select.css'

export type Choice = { value: string; label: string; lang?: string }
export type Group = { label: string; choices: Choice[] }

type Props = {
  id?: string
  /** The name of the list when no visible label gives it one. */
  label?: string
  value: string
  onChange: (value: string) => void
  /** Listed first, outside any group. */
  choices?: Choice[]
  groups?: Group[]
  /** The value cannot stay empty: the form refuses to be sent. */
  required?: boolean
  invalid?: boolean
}

/**
 * A list of choices drawn by the page, because the one of a native select
 * belongs to the browser and cannot follow the style of the site. It reads like
 * the select-only combobox of the ARIA authoring practices: a button that opens a
 * list, the arrow keys, Home and End, Enter, Escape, and typing the start of a
 * choice.
 */
export default function Select({ id, label, value, onChange, choices = [], groups = [], required, invalid }: Props) {
  const list = useId()
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(0)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const typed = useRef({ text: '', at: 0 })

  const all = [...choices, ...groups.flatMap((group) => group.choices)]
  const selected = all.findIndex((choice) => choice.value === value)
  const optionId = (index: number) => `${list}-${index}`

  // A click elsewhere closes the list.
  useEffect(() => {
    if (!open) return
    const away = (event: MouseEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', away)
    return () => document.removeEventListener('mousedown', away)
  }, [open])

  // The choice in use stays in view when the list opens or the keys move on it.
  useEffect(() => {
    if (open) document.getElementById(optionId(active))?.scrollIntoView?.({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, active])

  function show() {
    setActive(Math.max(selected, 0))
    setOpen(true)
  }

  function pick(index: number) {
    const choice = all[index]
    if (choice) onChange(choice.value)
    setOpen(false)
    button.current?.focus()
  }

  /** The next choice whose text starts with what was typed lately. */
  function find(key: string) {
    const now = Date.now()
    const text = (now - typed.current.at > 700 ? '' : typed.current.text) + key.toLowerCase()
    typed.current = { text, at: now }
    // The same letter again goes on to the next choice that has it.
    const repeated = [...text].every((letter) => letter === text[0])
    const start = (open ? active : Math.max(selected, 0)) + (repeated && text.length > 1 ? 1 : 0)
    const needle = repeated ? text[0] : text
    for (let step = 0; step < all.length; step++) {
      const index = (start + step) % all.length
      if (all[index].label.toLowerCase().startsWith(needle)) return index
    }
    return -1
  }

  function onKeyDown(event: KeyboardEvent) {
    const last = all.length - 1
    switch (event.key) {
      case 'ArrowDown':
      case 'ArrowUp': {
        event.preventDefault()
        if (!open) return show()
        const step = event.key === 'ArrowDown' ? 1 : -1
        setActive((current) => Math.min(Math.max(current + step, 0), last))
        return
      }
      case 'Home':
      case 'End':
        if (!open) return
        event.preventDefault()
        return setActive(event.key === 'Home' ? 0 : last)
      case 'Enter':
      case ' ':
        if (event.key === ' ' && typed.current.text && Date.now() - typed.current.at < 700) break
        event.preventDefault()
        return open ? pick(active) : show()
      case 'Escape':
        if (!open) return
        event.stopPropagation()
        return setOpen(false)
      case 'Tab':
        // Leaving the list keeps what the keys had reached.
        if (open) pick(active)
        return
    }
    if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const index = find(event.key)
      if (index < 0) return
      if (open) setActive(index)
      else if (all[index].value !== value) onChange(all[index].value)
    }
  }

  const option = (choice: Choice) => {
    const index = all.indexOf(choice)
    return (
      <li
        key={choice.value}
        id={optionId(index)}
        role="option"
        lang={choice.lang}
        data-value={choice.value}
        aria-selected={index === selected}
        className={index === active ? 'active' : undefined}
        // The button keeps the focus: the click only chooses.
        onMouseDown={(event) => event.preventDefault()}
        onMouseMove={() => setActive(index)}
        onClick={() => pick(index)}
      >
        {choice.label}
      </li>
    )
  }

  return (
    <div className="select" ref={root}>
      <button
        ref={button}
        id={id}
        type="button"
        role="combobox"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? list : undefined}
        aria-activedescendant={open ? optionId(active) : undefined}
        aria-invalid={invalid ? true : undefined}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={onKeyDown}
        onBlur={() => setOpen(false)}
      >
        <span>{all[selected]?.label}</span>
      </button>
      {required && (
        // Not seen: it makes the browser refuse a form whose choice is empty.
        <input
          className="select-required"
          tabIndex={-1}
          aria-hidden="true"
          required
          value={value}
          onChange={() => {}}
          onFocus={() => button.current?.focus()}
        />
      )}
      {open && (
        <ul id={list} role="listbox" tabIndex={-1}>
          {choices.map(option)}
          {groups.map((group) => (
            <li key={group.label} role="presentation">
              <ul role="group" aria-label={group.label}>
                <li role="presentation" className="group" aria-hidden="true">
                  {group.label}
                </li>
                {group.choices.map(option)}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
