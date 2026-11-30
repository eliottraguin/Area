# React UI and the AREA Workflow Builder

## Components and state

- Separate presentation from HTTP details using the project's client and hooks. Derive computable display values during render. Use effects to synchronise with external resources and clean up relevant subscriptions, timers, or requests when the view changes.
- Initialise edit forms from the received model and preserve fields that must survive a save. Use stable list identifiers when creating or reordering items.
- Keep filters and parameters in the URL when the router and flow require shareable navigation. Verify history, direct links, and state restoration after reload.

## Workflow builder

- Follow AREA's workflow model. Present one trigger, an ordered step list, and an optional condition with two branches that neither nest nor merge. Verify exact limits in the contract or acceptance criteria before implementing the representation.
- Load services, Actions, and REActions from the declared catalogue. Keep stable identifiers and distinguish display labels from submitted values. During edits, flag unavailable options or connections and preserve the rest of the draft.
- Support adding, removing, and reordering steps with the keyboard where the flow requires it. After an action, move focus to a relevant control and announce changes a screen reader would otherwise miss.
- Verify a representative workflow end to end. Choose a trigger and actions, add a condition if in scope, check errors, save, reopen, and confirm the same configuration. For editing flows, check existing automations too.

## Accessibility and translations

- Follow the project's WCAG AA target. Use native controls where appropriate, accessible names for interactive icons, structured headings, and error descriptions associated with their fields. Use visible status indicators in addition to colour.
- Check tab order, dialog focus, and focus restoration. Test reflow at 320 px when the builder or layout changes. Test changed controls with the keyboard even when automated checks pass.
- Follow the project's i18n conventions for visible strings and accessible names. Use existing plural and locale formatting utilities. Verify affected languages, including long labels, validation, and switching languages.

[React documentation on effects](https://react.dev/learn/you-might-not-need-an-effect)
