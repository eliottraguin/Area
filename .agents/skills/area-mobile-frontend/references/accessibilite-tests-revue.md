# Android Accessibility, Translations, Testing, and Review

## Verify the user experience

- Follow AREA's WCAG AA target. Give controls accessible names, roles, states, and values. Accompany status colours with labels, make errors understandable, and announce important changes without repeating every refresh.
- With TalkBack, verify reading order, clear labels, navigation between screens, selectors, enabled and disabled states, and focus restoration after dialogs. Check touch targets, contrast, enlarged text, and narrow layouts.
- Use shared catalogues for labels, errors, and accessible announcements. Respect plural rules and date formats. Check French and English in the changed flow and label technical identifiers appropriately when users see them.
- Record the accessibility audit scope, test setup, findings, and fixes. List flows that still need testing.

## Choose relevant checks

| Change | Expected verification |
|---|---|
| Screen or navigation | Targeted checks for real interactions, empty states, errors, or Back navigation, depending on the diff. |
| API address or session | Switch between two mocked or controlled servers. Verify that the previous session is cleared and late responses are ignored. |
| Monitoring or mutation | Check server status, pending behaviour, rejection, and the state after fetching again. |
| Native configuration | Build, install, and run on Android. Verify the changed redirect, permission, or dependency. |
| Accessibility | Check TalkBack access to relevant controls, reading order, and rendering with enlarged text. |

- Run lint, TypeScript checks, and tests through the workspace scripts. Use existing tools, such as React Native Testing Library for interactions and a native setup for complete flows. Add a test when it covers a gap in the current suite.
- In review, order regressions by impact. Give the file and line, condition, and observable result. For example, an old server response can update the list after the server address changes. Ignore stale results and test switching servers during a load.
- Report the result, commands run, and differences between emulator and device checks and between mock and real APIs.

- [React Native accessibility](https://reactnative.dev/docs/accessibility)
