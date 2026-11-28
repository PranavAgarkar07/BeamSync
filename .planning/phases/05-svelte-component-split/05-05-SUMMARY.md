# 05-05 — SendView extraction

**Status:** complete
**Plan:** `.planning/phases/05-svelte-component-split/05-05-PLAN.md`
**Requirement:** SVE-03 (SEND view split)

## What was done

Extracted the entire SEND mode block from `desktop/frontend/src/App.svelte`
into `desktop/frontend/src/views/SendView.svelte` (247 lines), preserving
markup, class names, copy strings and tokens byte-for-byte.

### Commits
- `42b6f34`-era work — no separate commits; see git log for the App.svelte
  wiring change. (SendView created + shell wiring + style removal committed
  together as the 05-05 refactor.)

### Changes

| File | Change |
|---|---|
| `desktop/frontend/src/views/SendView.svelte` | new — presentation-only view; `createEventDispatcher` for `closeSession` / `copyUrl`; bare event forwarding for `dropped` / `filesSelected` / `requestPicker` |
| `desktop/frontend/src/App.svelte` | `-203 / +26` lines; SEND `{:else if mode === "SEND"}` block replaced by `<SendView …/>`; inline SEND `<style>` removed; `copySenderUrl` retained in shell |

### Props consumed by SendView
`senderFiles`, `showSenderDialog`, `qrImage`, `senderUrl`, `transferStats`,
`transferStatsNow`, `transferSpeeds`, `activeSpeedDirection`, `transferHistory`,
`sessionLog`, `formatSize`, `formatDuration`, `formatTransferTime` — all
previously local to the App.svelte SEND block.

### Events emitted
- `closeSession` → shell sets `showSenderDialog = false`
- `copyUrl` → shell calls `copySenderUrl()` (clipboard write + toast)
- `dropped` / `filesSelected` / `requestPicker` → forwarded verbatim to
  `handleDropZoneFiles` / `startSend` (bare forwarding, per plan)

## Verification
- `npm run check` → 0 errors, 1 pre-existing warning (`Typewriter.svelte`,
  unrelated).
- `npm run lint` clean; `npm run build` succeeds; `dist/.gitkeep` restored.
- App.svelte 1697 → 1520 lines.
- Render-identical: class set, copy strings and tokens identical to the
  replaced block (verified by diff inspection; no class renamed, no string
  altered, no token substituted).

## Notes
- `@keyframes ping` / `.radar-ping-small` live in SendView's own `<style>`,
  matching the original block-local definition (was never in the global
  stylesheet).