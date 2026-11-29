# 05-07 — SettingsView extraction

**Status:** complete
**Plan:** `.planning/phases/05-svelte-component-split/05-07-PLAN.md`
**Requirement:** SVE-04 (SETTINGS view split)

## What was done

Extracted the entire SETTINGS mode block from `desktop/frontend/src/App.svelte`
(lines 1191-1321) into `desktop/frontend/src/views/SettingsView.svelte`, preserving
markup, class names, copy strings and tokens byte-for-byte.

### Commits
- `12ef352`-era work — see git log for the 05-07 refactor commit.

### Changes

| File | Change |
|---|---|
| `desktop/frontend/src/views/SettingsView.svelte` | new — presentation-only view; `createEventDispatcher` for 12 UI-SPEC events; device/extension CRUD (`upsertDevice`, `updateDeviceName`, `addTrustedDevice`, `removeTrustedDevice`, `addBlockedDevice`, `removeBlockedDevice`, `addBlockedExt`, `removeBlockedExt`) moved here with `isValidIPv4` imported from `../lib/utils.js` |
| `desktop/frontend/src/App.svelte` | SETTINGS block replaced by `<SettingsView>`; `isValidIPv4` removed from App imports; device/ext CRUD functions deleted; `settingsDirty` retained in shell and bound via `bind:dirty` |

### Props consumed by SettingsView
`settings`, `theme`, `soundEnabled`, `savePath`, `dirty`, `toast` — all
previously local to the App.svelte SETTINGS block.

### Events emitted (12, per UI-SPEC contract)
`changeTheme`, `toggleTheme`, `changeSavePath`, `settingsMode`,
`addTrustedDevice`, `removeTrustedDevice`, `updateDeviceName`,
`addBlockedDevice`, `removeBlockedDevice`, `addBlockedExt`,
`removeBlockedExt`, `toggleSound`, `saveSettings`.

### Shell handlers wired
- `changeTheme` → `applyTheme(detail.theme)`
- `toggleTheme` → `toggleTheme()`
- `changeSavePath` → `changeSavePath()`
- `saveSettings` → `saveSettings()` (Wails `SaveTransferSettings` stays in shell)
- `toggleSound` → updates `soundEnabled`, `localStorage`, plays click sound
- `dirty` two-way bound to shell `settingsDirty` (component sets it on mutation, shell clears on save)

### Toast delegation
`upsertDevice` validation toasts (`Enter a valid IPv4 address`,
`Device list limit reached`, `Device already exists`) are emitted via the
`toast` prop callback — shell owns toast state, preserving the original
behavior exactly.

## Verification
- `npm run check` → 0 errors, 2 pre-existing warnings (`Typewriter.svelte`
  `speed` unused; empty `.theme-opt` ruleset — class retained for
  render-identical markup).
- `npm run lint` → 0 errors, 1 pre-existing warning (`Typewriter.svelte`).
- `npm run build` succeeds; `dist/.gitkeep` restored.
- Render-identical spot check: **50 inline `style="…"` occurrences** in both
  the original block and the extracted component (byte-count match); class
  token set identical (`mode-wrapper`, `nb-card`, `nb-btn`, `nb-input`,
  `nb-badge`, `theme-opt`); all 18 copy strings verbatim.
- No `window.go.main.App` or `../wailsjs/` imports in SettingsView.
- No `document.documentElement` access in SettingsView (theme events go up).

## Notes
- `@keyframes ping` / `.radar-ping-small` were never in SETTINGS scope, so
  nothing was lost from the shell stylesheet.
- `saveSettings` prop kept as a no-op default to satisfy the UI-SPEC contract
  (shell overrides via `on:saveSettings`); the actual save button dispatches
  the event, not the prop.