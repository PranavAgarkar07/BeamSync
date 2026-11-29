// src/lib/wails.js
//
// Central Wails store for BeamSync.
//
// Every Wails call the frontend makes routes through this module instead of
// importing the generated App bindings or the runtime helpers directly,
// so a binding rename breaks at compile time rather than at runtime
// (PITFALLS 3a / T-05-01-01). Components import `./lib/wails.js`, never
// `window.go.main.App` or `window.runtime`.
//
// Generated bindings:
//   - bindings/desktop/app.js       (the App service methods)
//   - bindings/desktop/models.js    (ReceivedFile, UpdateInfo, ...)
//
// Runtime helpers:
//   - @wailsio/runtime               (Events, Browser)

import { App } from "../../bindings/desktop/index.js";
import { Events, Browser } from "@wailsio/runtime";

const {
  StartReceiverDefault,
  StartSender,
  SendFiles,
  PlaySound,
  OpenFile,
  ResetApp,
  GetReceivedFiles,
  GetSavePath,
  SetSavePath,
  GetTransferSettings,
  SaveTransferSettings,
  ApproveTransfer,
  RejectTransfer,
  GetVersion,
} = App;

// `runtime` keeps the existing `runtime.GetVersion()` call site in
// App.svelte working while the rest of the app uses named imports.
export const runtime = { GetVersion };

// ---------------------------------------------------------------------------
// Runtime adapters
//
// Wails v3 replaced the procedural runtime helpers with object APIs. These
// adapters preserve the v2-shaped names the components already use, so the UI
// does not need to know which Wails version it runs on.
// ---------------------------------------------------------------------------

/**
 * Subscribe to a Wails event.
 *
 * v3 handlers receive a WailsEvent object; BeamSync components expect the
 * event payload directly, so unwrap `event.data` here.
 */
export function EventsOn(eventName, callback) {
  return Events.On(eventName, (event) => callback(event?.data));
}

/** Remove every Wails event listener. */
export function EventsOffAll() {
  Events.OffAll();
}

/** Open a URL in the user's default browser. */
export function BrowserOpenURL(url) {
  return Browser.OpenURL(url);
}

// v3 handles OS file drops in Go. main.go re-emits them as `native_file_drop`
// with absolute paths, which is what SendFiles needs.
let fileDropUnsubscribe = null;

/**
 * Subscribe to native OS file drops.
 *
 * The callback keeps the v2 signature `(x, y, paths)`. v3 does not expose
 * drop coordinates to the frontend bridge, so x/y are always 0.
 */
export function OnFileDrop(callback) {
  if (fileDropUnsubscribe) {
    fileDropUnsubscribe();
  }
  fileDropUnsubscribe = Events.On("native_file_drop", (event) => {
    const paths = Array.isArray(event?.data) ? event.data : [];
    callback(0, 0, paths);
  });
}

/** Unsubscribe from native OS file drops. */
export function OnFileDropOff() {
  if (fileDropUnsubscribe) {
    fileDropUnsubscribe();
    fileDropUnsubscribe = null;
  }
}

export {
  StartReceiverDefault,
  StartSender,
  SendFiles,
  PlaySound,
  OpenFile,
  ResetApp,
  GetReceivedFiles,
  GetSavePath,
  SetSavePath,
  GetTransferSettings,
  SaveTransferSettings,
  ApproveTransfer,
  RejectTransfer,
  GetVersion,
};
