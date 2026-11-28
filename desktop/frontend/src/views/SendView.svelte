<script>
  /**
   * SendView — SEND mode of BeamSync.
   *
   * Extracted verbatim from App.svelte (Phase 5, Plan 05-05, SVE-03).
   * Presentation only: every Wails call stays in the App shell.
   *
   * Events dispatched here:
   *   - closeSession  → shell sets showSenderDialog = false
   *   - copyUrl       → shell copies senderUrl and toasts "Link copied!"
   *
   * FileDropZone's own events (dropped, filesSelected, requestPicker) are
   * forwarded to the shell unchanged with Svelte 3 bare event forwarding —
   * component events do not bubble, and the shell owns startSend /
   * sendSelectedFiles.
   *
   * No visual change: markup, class names, copy strings and tokens are
   * identical to the block this component replaced.
   */
  import { createEventDispatcher } from "svelte";
  import { fly } from "svelte/transition";
  import { FileDropZone, TransferStatsDashboard, ActivityPanel } from "../design-system/index.js";

  export let senderFiles = [];
  export let showSenderDialog = false;
  export let qrImage = "";
  export let senderUrl = "";
  export let transferStats = {
    startedAt: "",
    filesReceived: 0,
    bytesReceived: 0,
    filesSent: 0,
    bytesSent: 0,
    activeUploads: 0,
    activeDownloads: 0,
    lastFilename: "",
    lastDirection: "",
  };
  export let transferStatsNow = Date.now();
  export let transferSpeeds = { receive: "Idle", send: "Idle" };
  export let activeSpeedDirection = "";
  export let transferHistory = [];
  export let sessionLog = [];
  export let formatSize;
  export let formatDuration;
  export let formatTransferTime;

  const dispatch = createEventDispatcher();
</script>

<div class="mode-wrapper" in:fly={{ y: 15, duration: 250 }}>
  <div class="send-split" class:send-split--active={showSenderDialog}>
    <div class="send-sidebar" class:send-sidebar--compact={showSenderDialog}>
      <FileDropZone
        files={senderFiles}
        on:dropped
        on:filesSelected
        on:requestPicker
      />
    </div>

    {#if showSenderDialog}
      <div class="send-main" in:fly={{ x: 20, duration: 300, delay: 100 }}>
        <div class="sender-dialog">
          <div class="sender-header">
            <span class="radar-ping-small"></span>
            <h3>READY TO SEND</h3>
          </div>
          <p class="sender-desc">Scan the QR code on the receiving device to download</p>

          {#if qrImage}
            <div class="qr-frame">
              <img src={qrImage} alt="Sender QR" class="sender-qr" />
            </div>
          {/if}

          <div class="url-action-bar">
            <span class="url-label">Or share this link:</span>
            <div class="url-box">
              <input class="url-input nb-mono" readonly value={senderUrl} />
              <button
                class="nb-btn nb-btn--primary"
                on:click={() => dispatch("copyUrl")}>COPY</button
              >
            </div>
          </div>

          <TransferStatsDashboard
            stats={transferStats}
            now={transferStatsNow}
            direction="send"
            currentSpeed={transferSpeeds.send}
            speedActive={activeSpeedDirection === "send"}
          />

          <button
            class="nb-btn nb-btn--danger close-btn"
            on:click={() => dispatch("closeSession")}>CLOSE SESSION</button
          >
        </div>
      </div>
    {/if}
  </div>

  <ActivityPanel {transferHistory} {sessionLog} {formatSize} {formatDuration} {formatTransferTime} />
</div>

<style>
  .sender-dialog {
    padding: var(--nb-space-6);
    background: var(--nb-surface);
    border: var(--nb-border-lg);
    box-shadow: 6px 6px 0px var(--nb-shadow-color);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--nb-space-4);
    margin-top: var(--nb-space-6);
  }

  .sender-header {
    display: flex;
    align-items: center;
    gap: var(--nb-space-3);
    background: var(--nb-bg);
    border: var(--nb-border-md);
    padding: var(--nb-space-2) var(--nb-space-4);
  }

  .sender-header h3 {
    margin: 0;
    font-family: var(--nb-font-display);
    font-size: var(--nb-text-lg);
    font-weight: 800;
  }

  .sender-desc {
    color: var(--nb-text);
    font-weight: var(--nb-fw-bold);
    margin-bottom: var(--nb-space-2);
    text-align: center;
  }

  .radar-ping-small {
    width: 12px;
    height: 12px;
    background: var(--nb-primary);
    border-radius: 50%;
    animation: ping 1.5s cubic-bezier(0, 0, 0.2, 1) infinite;
  }

  @keyframes ping {
    75%, 100% {
      transform: scale(3);
      opacity: 0;
    }
  }

  .qr-frame {
    background: var(--nb-bg);
    padding: var(--nb-space-4);
    border: var(--nb-border-lg);
    box-shadow: var(--nb-shadow-md);
    margin: var(--nb-space-2) 0;
  }

  .sender-qr {
    width: 200px;
    height: 200px;
    display: block;
    background: #ffffff;
  }

  .url-action-bar {
    width: 100%;
    max-width: 400px;
    display: flex;
    flex-direction: column;
    gap: var(--nb-space-2);
    margin-bottom: var(--nb-space-3);
  }

  .url-label {
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-sm);
    font-weight: var(--nb-fw-bold);
  }

  .url-box {
    display: flex;
    width: 100%;
    border: var(--nb-border-md);
    background: var(--nb-bg);
  }

  .url-input {
    flex: 1;
    background: transparent;
    border: none;
    padding: var(--nb-space-3);
    outline: none;
    min-width: 0;
    color: var(--nb-text);
  }

  .close-btn {
    width: 100%;
    max-width: 400px;
    margin-top: var(--nb-space-2);
  }

  .send-split {
    display: flex;
    flex-direction: row;
    align-items: flex-start;
    gap: var(--nb-space-6);
    width: 100%;
    max-width: 600px;
    transition: max-width 400ms cubic-bezier(.2, 0, 0, 1);
    will-change: max-width;
    margin: 0 auto;
  }
  .send-split--active {
    max-width: 1000px;
  }

  .send-sidebar {
    width: 100%;
    flex-shrink: 0;
    transition: max-width 400ms cubic-bezier(.2, 0, 0, 1);
    will-change: max-width;
  }
  .send-sidebar--compact {
    max-width: 420px;
  }

  .send-main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--nb-space-6);
  }
  .send-main .sender-dialog {
    margin-top: 0;
  }
</style>
