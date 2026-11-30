# React Native Screens, Workflow Monitoring, and Navigation

## Build AREA flows

- Use the existing router and entry point. Keep the server address, sign-in, list, and details in their designated screens. After sign-in or an account switch, check Back navigation and direct access to protected screens.
- Display workflows and their latest status from server responses. Distinguish the enabled setting from execution status. Show history, steps, and errors according to the contract and milestone. Give useful labels to server states the client does not yet recognise.
- When enable or disable is in scope, send the action the user chose. Indicate the pending state, disable the control during the operation where appropriate, and update it from the confirmed response. If the project uses optimistic updates, restore a consistent state after failure.
- For asynchronously accepted runs, display acceptance and progress using API states. Show success once the server confirms it. Leave workflow creation and step editing to the web builder.

## Manage state and native interaction

- Reuse the repository's cache and components. Keep server data in the shared source and form values in the relevant screen. Cancel requests or ignore stale results when the screen, account, or server changes.
- Provide an explicit refresh and refresh on foreground return when needed. If polling is required, avoid overlapping requests. Follow project conventions for stopping when the screen loses focus or the run reaches a terminal state.
- Check the Back button, on-screen keyboard, safe areas, and narrow screen layout. Use stable keys. For long histories, use a virtualised list if needed and respect API pagination.
- Give recoverable errors clear labels and actions. Retain the address or useful inputs after a failed sign-in without keeping unnecessary secrets.
