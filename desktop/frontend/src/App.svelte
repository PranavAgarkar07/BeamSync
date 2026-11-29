<script>
  import "./app.css";
  import {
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
    EventsOn,
    EventsOffAll,
    BrowserOpenURL,
    OnFileDrop,
    OnFileDropOff,
    runtime,
  } from "./lib/wails.js";
  import {
    EVT_DEVICE_CONNECTED,
    EVT_DEVICE_DISCONNECTED,
    EVT_TRANSFER_REQUEST,
    EVT_FILE_RECEIVED,
    EVT_TRANSFER_LOGGED,
    EVT_TRANSFER_STATS,
    EVT_UPLOAD_PROGRESS,
    EVT_DOWNLOAD_PROGRESS,
    EVT_URL_CHANGED,
    EVT_TOKEN_ROTATED,
    EVT_SENDER_STARTED,
    EVT_SENDER_FILES,
    EVT_UPDATE_AVAILABLE,
    EVT_SERVER_ERROR,
  } from "./lib/events.js";
  import {
    formatDuration,
    formatSize,
    fileIcon,
    normalizeTransferStats,
  } from "./lib/utils.js";
  import QRCode from "qrcode";
  import { onMount, onDestroy } from "svelte";
  import { fly } from "svelte/transition";
  import SplashScreen from "./SplashScreen.svelte";

  // ── Splash screen ─────────────────────────────────────────────────────────
  let showSplash = true;

  import {
    TopNavBar,
    TransferComplete,
  } from "./design-system/index.js";
  import ReceiveView from "./views/ReceiveView.svelte";
  import SendView from "./views/SendView.svelte";
  import SettingsView from "./views/SettingsView.svelte";

  // Logo asset
  import logoImg from "./assets/images/icon.png";

  const QR_GENERATION_DEBOUNCE_MS = 100;

  // ── App State ──────────────────────────────────────────────────────────────
  let mode = "RECEIVE"; // "RECEIVE" | "SEND" | "ABOUT" | "SETTINGS"
  let connectionState = "IDLE"; // "IDLE" | "WAITING" | "CONNECTED" | "DISCONNECTED"

  let qrImage = "";
  let qrGenerationTimer;
  let serverUrl = "";
  let senderUrl = "";
  let senderFiles = []; // [{name, sizeBytes}] — populated from sender_files event
  let transferHistory = [];
  let appVersion = 'v3.0.0';
  let sessionLog = [];
  let transferStats = {
    startedAt: new Date().toISOString(),
    filesReceived: 0,
    bytesReceived: 0,
    filesSent: 0,
    bytesSent: 0,
    activeUploads: 0,
    activeDownloads: 0,
    lastFilename: "",
    lastDirection: "",
  };
  let transferStatsNow = Date.now();
  let transferStatsTimer;
  let transferStatsThrottleTimer;
  let pendingTransferStats = null;
  let lastTransferStatsUpdateAt = 0;
  let transferSpeeds = {
    receive: "Idle",
    send: "Idle",
  };
  let activeSpeedDirection = "";

  const TRANSFER_STATS_THROTTLE_MS = 1000;

  let receivedFiles = [];
  let progress = {
    active: false,
    filename: "",
    percent: 0,
    speed: "0 MB/s",
    received: "0.00 MB",
    total: "0.00 MB",
    timeRemaining: "—",
    totalTime: "0s",
    speedColor: "#ffb000",
  };
  let lastProgressTime = 0;
  let lastLoaded = 0;
  let progressStartTime = 0; // Track when transfer started
  let speedHistory = []; // Rolling average for smooth speed display

  let showSenderDialog = false;
  let dragCounter = 0;
  let isDragOver = false;
  let dropGuard = false;
  let savePath = ""; // persisted save directory

  // ── Transfer Settings ──────────────────────────────────────────────────
  let settings = {
    mode: "ask_first",
    maxFileSizeMB: 0,
    blockedExtensions: [],
    trustedDevices: [],
    blockedDevices: [],
  };
  let settingsDirty = false;
    let transferRequest = null;

  // ── Sound toggle ────────────────────────────────────────────────────────
  let soundEnabled = localStorage.getItem("beamsync_sound") !== "false";

  // ── Theme switcher (light/dark) ─────────────────────────────────────────
  let theme = localStorage.getItem("beamsync_theme") || "light";
  function applyTheme(t) {
    theme = t;
    localStorage.setItem("beamsync_theme", t);
    if (typeof document !== "undefined") {
      document.documentElement.classList.toggle("dark", t === "dark");
      document.documentElement.setAttribute("data-theme", t);
    }
  }
  function toggleTheme() {
    const next = theme === "dark" ? "light" : "dark";
    applyTheme(next);
    playSound("blip");
  }

  // ── Update banner ───────────────────────────────────────────────────────
  let updateInfo = null; // { latestVersion, releaseUrl, releaseNotes }
  let updateDismissed = false;
  $: showUpdateBanner = updateInfo !== null && !updateDismissed;

  // ── Batch transfer tracking ──────────────────────────────────────────
  let batchCount = 0; // files received this session
  let batchTimer = null; // resets batchCount after idle
  let showTickAnim = false; // drives the "all done" tick overlay
  let lastBatchCount = 0;

  // ── Toast system ──────────────────────────────────────────────────────────
  let toasts = [];
  let _tid = 0;
  let _progressTimeout; // watchdog: clears stale progress if phone drops mid-upload

  function toast(msg, type = "info") {
    const id = ++_tid;
    toasts = [...toasts, { id, msg, type }];
    setTimeout(() => {
      toasts = toasts.filter((t) => t.id !== id);
    }, 3200);
  }

  function addSessionEntry(title, detail = "", type = "info") {
    const now = new Date();
    sessionLog = [
      {
        id: `${now.getTime()}-${sessionLog.length}`,
        title,
        detail,
        type,
        time: now.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }),
      },
      ...sessionLog,
    ].slice(0, 12);
  }

  function transferStatsChanged(nextStats) {
    return Object.keys(nextStats).some((key) => nextStats[key] !== transferStats[key]);
  }

  function applyTransferStats(nextStats) {
    transferStats = nextStats;
    transferStatsNow = Date.now();
    lastTransferStatsUpdateAt = transferStatsNow;
  }

  function scheduleTransferStatsUpdate(nextStats) {
    if (!transferStatsChanged(nextStats)) return;

    const now = Date.now();
    const elapsed = now - lastTransferStatsUpdateAt;
    if (elapsed >= TRANSFER_STATS_THROTTLE_MS) {
      clearTimeout(transferStatsThrottleTimer);
      pendingTransferStats = null;
      applyTransferStats(nextStats);
      return;
    }

    pendingTransferStats = nextStats;
    if (transferStatsThrottleTimer) return;

    transferStatsThrottleTimer = setTimeout(() => {
      transferStatsThrottleTimer = null;
      if (!pendingTransferStats) return;
      const latestStats = pendingTransferStats;
      pendingTransferStats = null;
      applyTransferStats(latestStats);
    }, TRANSFER_STATS_THROTTLE_MS - elapsed);
  }

  function formatTransferTime(value) {
    if (!value) return "Now";
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return "Now";
    return parsed.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  }

  function resetTransferStats() {
    transferStats = {
      startedAt: new Date().toISOString(),
      filesReceived: 0,
      bytesReceived: 0,
      filesSent: 0,
      bytesSent: 0,
      activeUploads: 0,
      activeDownloads: 0,
      lastFilename: "",
      lastDirection: "",
    };
    transferSpeeds = { receive: "Idle", send: "Idle" };
    activeSpeedDirection = "";
    transferStatsNow = Date.now();
  }

  // ── Cursor glow ─────────────────────────────────────────────────────────
  function handleMouseMove() {
    // legacy mouse glow removed
  }

  // ── Mount / Unmount ─────────────────────────────────────────────────────
  onMount(async () => {
    // Apply persisted theme before anything renders
    applyTheme(theme);
    EventsOffAll();
    transferStatsTimer = setInterval(() => {
      transferStatsNow = Date.now();
    }, 1000);

    try {
      appVersion = await runtime.GetVersion();
    } catch { /* fallback already set */ }

    // Load settings
    try {
      settings = await GetTransferSettings();
    } catch (_e) { /* settings not yet persisted */ }

    EventsOn(EVT_DEVICE_CONNECTED, () => {
      connectionState = "CONNECTED";
      playSound("connect");
      addSessionEntry("Device connected", "Ready for local transfer", "success");
      toast("⚡ Device linked to network", "success");
    });
    EventsOn(EVT_DEVICE_DISCONNECTED, () => {
      connectionState = "DISCONNECTED";
      playSound("click");
      addSessionEntry("Device disconnected", "Session link was lost", "warn");
      toast("💔 Signal lost — device disconnected", "warn");
    });
    EventsOn(EVT_TRANSFER_REQUEST, (dataStr) => {
      playSound("connect");
      transferRequest = JSON.parse(dataStr);
      addSessionEntry("Transfer request", transferRequest.filename, "info");
    });
    EventsOn(EVT_FILE_RECEIVED, (filename) => {
      refreshFileList();
      clearTimeout(_progressTimeout);
      clearTimeout(qrGenerationTimer);
      generateQR(serverUrl);
      progress = {
        active: false,
        filename: "",
        percent: 0,
        speed: "0 MB/s",
        received: "0.00 MB",
        total: "0.00 MB",
        timeRemaining: "—",
        totalTime: "0s",
        speedColor: "#ffb000",
      };
      lastLoaded = 0;
      lastProgressTime = 0;
      progressStartTime = 0;
      speedHistory = [];
      transferSpeeds = { ...transferSpeeds, receive: "Idle" };
      activeSpeedDirection = "";

      batchCount += 1;
      clearTimeout(batchTimer);
      batchTimer = setTimeout(() => {
        if (batchCount > 0) {
          playSound("success");
          lastBatchCount = batchCount;
          showTickAnim = true;
          batchCount = 0;
        }
      }, 2500);

      toast(`✅ Received: ${filename}`, "success");
    });
    EventsOn(EVT_TRANSFER_LOGGED, (dataStr) => {
      try {
        const record = JSON.parse(dataStr);
        transferHistory = [record, ...transferHistory.filter((item) => item.id !== record.id)].slice(0, 20);
        const verb = record.direction === "send" ? "Sent" : "Received";
        const status = record.status === "failed" ? "failed" : record.status === "pending" ? "pending" : "completed";
        if (record.direction === "send") {
          transferSpeeds = { ...transferSpeeds, send: "Idle" };
          if (activeSpeedDirection === "send") activeSpeedDirection = "";
        }
        addSessionEntry(`${verb} ${status}`, record.filename, record.status === "failed" ? "error" : "success");
      } catch {
        addSessionEntry("Transfer logged", dataStr, "info");
      }
    });
    EventsOn(EVT_TRANSFER_STATS, (dataStr) => {
      try {
        const nextStats = JSON.parse(dataStr);
        scheduleTransferStatsUpdate(normalizeTransferStats(nextStats, transferStats.startedAt));
      } catch {
        addSessionEntry("Stats update failed", "Unable to read transfer stats", "warn");
      }
    });

    const formatTime = (seconds) => {
      if (isNaN(seconds) || !isFinite(seconds)) return "—";
      if (seconds < 0) return "—";
      if (seconds < 60) return `${Math.round(seconds)}s`;
      const mins = Math.floor(seconds / 60);
      const secs = Math.round(seconds % 60);
      if (mins < 60) return `${mins}m ${secs}s`;
      const hours = Math.floor(mins / 60);
      const remainMins = mins % 60;
      return `${hours}h ${remainMins}m`;
    };

    const getSpeedColor = (speedMBps) => {
      if (speedMBps > 10) return "#00ff00";
      if (speedMBps > 5) return "#ffb000";
      return "#ff6b6b";
    };

    const calculateSmoothedSpeed = (currentSpeed) => {
      speedHistory.push(currentSpeed);
      if (speedHistory.length > 10) speedHistory.shift();
      const avg = speedHistory.reduce((a, b) => a + b, 0) / speedHistory.length;
      return avg;
    };

    const handleProgressUpdate = (data, direction) => {
      const parts = data.split("|");
      if (parts.length < 3) return;
      const [filename, wStr, tStr] = parts;
      const written = parseInt(wStr);
      const total = parseInt(tStr);
      const now = Date.now();
      const dt = (now - lastProgressTime) / 1000;

      if (progressStartTime === 0) {
        progressStartTime = now;
      }

      let instantSpeed = 0;
      if (dt > 0 && lastProgressTime > 0) {
        instantSpeed = (written - lastLoaded) / dt / 1048576;
      }

      const smoothedSpeed = calculateSmoothedSpeed(Math.max(0, instantSpeed));
      const speedStr = `${Math.max(0, smoothedSpeed).toFixed(2)} MB/s`;
      const speedColor = getSpeedColor(smoothedSpeed);
      transferSpeeds = { ...transferSpeeds, [direction]: speedStr };
      activeSpeedDirection = direction;

      let timeRemaining = "—";
      if (smoothedSpeed > 0) {
        const remainingBytes = total - written;
        const secondsRemaining = remainingBytes / (smoothedSpeed * 1048576);
        timeRemaining = formatTime(secondsRemaining);
      }

      const elapsedSeconds = (now - progressStartTime) / 1000;
      const totalTimeStr = formatTime(elapsedSeconds);

      lastLoaded = written;
      lastProgressTime = now;
      const pct =
        total > 0 ? Math.min(100, Math.round((written / total) * 100)) : -1;

      progress = {
        active: true,
        filename,
        percent: pct,
        speed: speedStr,
        received: `${(written / 1048576).toFixed(2)} MB`,
        total: total > 0 ? `${(total / 1048576).toFixed(2)} MB` : 'Unknown',
        timeRemaining,
        totalTime: totalTimeStr,
        speedColor,
      };

      if (connectionState !== "CONNECTED") connectionState = "CONNECTED";
      clearTimeout(batchTimer);
      clearTimeout(_progressTimeout);
      _progressTimeout = setTimeout(() => {
        progress = {
          active: false,
          filename: "",
          percent: 0,
          speed: "0 MB/s",
          received: "0.00 MB",
          total: "0.00 MB",
          timeRemaining: "—",
          totalTime: "0s",
          speedColor: "#ffb000",
        };
        lastLoaded = 0;
        lastProgressTime = 0;
        progressStartTime = 0;
        speedHistory = [];
        transferSpeeds = { ...transferSpeeds, [direction]: "Idle" };
        activeSpeedDirection = "";
      }, 30000);
    };

    EventsOn(EVT_UPLOAD_PROGRESS, (data) => handleProgressUpdate(data, "receive"));
    EventsOn(EVT_DOWNLOAD_PROGRESS, (data) => handleProgressUpdate(data, "send"));
    EventsOn(EVT_URL_CHANGED, (newURL) => {
      serverUrl = newURL;
      generateQR(newURL);
      if (showSenderDialog) senderUrl = newURL;
      toast("🔄 Network changed — QR refreshed", "info");
    });
    EventsOn(EVT_TOKEN_ROTATED, (newURL) => {
      serverUrl = newURL;
      generateQR(newURL);
      if (showSenderDialog) senderUrl = newURL;
      toast("🔐 Security token rotated — QR updated", "info");
    });
    EventsOn(EVT_SENDER_STARTED, (url) => {
      senderUrl = url;
      showSenderDialog = true;
      generateQR(url);
    });
    EventsOn(EVT_SENDER_FILES, (raw) => {
      try {
        senderFiles = JSON.parse(raw);
      } catch {
        senderFiles = [];
      }
    });

    EventsOn(EVT_UPDATE_AVAILABLE, (raw) => {
      try {
        updateInfo = JSON.parse(raw);
      } catch {
        updateInfo = null;
      }
    });

    // Failover: backend emits our own message (with manual fix steps) whenever
    // the receiver/sender cannot start — bind denied, firewall setup
    // failed/cancelled, no free port. Toast it; per-flow state is handled
    // where the call was made.
    EventsOn(EVT_SERVER_ERROR, (msg) => {
      toast(`❌ ${msg}`, "error");
      addSessionEntry("Server failed to start", msg, "error");
    });

    await initReceiver();
    try {
      savePath = await GetSavePath();
    } catch {
      savePath = "";
    }

    OnFileDrop((_x, _y, filePaths) => {
      handleNativeDrop(filePaths);
    });
  });

  onDestroy(() => {
    EventsOffAll();
    OnFileDropOff();
    clearTimeout(batchTimer);
    clearTimeout(_progressTimeout);
    clearTimeout(qrGenerationTimer);
    clearTimeout(transferStatsThrottleTimer);
    clearInterval(transferStatsTimer);
  });

  async function initReceiver() {
    connectionState = "WAITING";
    playSound("startup");
    try {
      const res = await StartReceiverDefault();
      if (res.startsWith("Error:")) {
        // Detail toast already came from the server_error event.
        serverUrl = "";
        connectionState = "DISCONNECTED";
        return;
      }
      serverUrl = res;
    } catch {
      serverUrl = "";
      toast("❌ Failed to start receiver", "error");
      connectionState = "IDLE";
      return;
    }
    generateQR(serverUrl);
    await refreshFileList();
  }

  async function refreshFileList() {
    try {
      const files = await GetReceivedFiles();
      if (files) receivedFiles = files;
    } catch {
      /* non-blocking */
    }
  }

  async function switchMode(newMode) {
    const alreadySameMode = mode === newMode;
    if (alreadySameMode && connectionState === "CONNECTED") return;
    playSound("blip");
    mode = newMode;
    if (newMode === "RECEIVE" && connectionState !== "CONNECTED") {
      await resetAll();
      await initReceiver();
    }
  }

  function openLink(url) {
    BrowserOpenURL(url);
  }

  async function startSend() {
    playSound("click");
    const result = await StartSender();
    if (result === "Cancelled") {
      toast("Sender cancelled", "info");
      return;
    }
    if (result.startsWith("Error:")) {
      // Detail toast already came from the server_error event.
      return;
    }
    senderUrl = result;
    showSenderDialog = true;
    generateQR(result);
  }

  async function sendSelectedFiles(filePaths) {
    if (!filePaths || filePaths.length === 0) return;
    playSound("click");
    const result = await SendFiles(filePaths);
    if (result === "Cancelled") {
      toast("Sender cancelled", "info");
      return;
    }
    if (result.startsWith("Error:")) {
      // Detail toast already came from the server_error event.
      return;
    }
    senderUrl = result;
    showSenderDialog = true;
    generateQR(result);
  }

  function generateQR(text) {
    if (!text) return;
    clearTimeout(qrGenerationTimer);
    qrGenerationTimer = setTimeout(() => {
      QRCode.toDataURL(
        text,
        {
          width: 220,
          margin: 2,
          color: { dark: "#0A0A0A", light: "#00000000" },
        },
        (err, url) => {
          if (!err) qrImage = url;
        },
      );
    }, QR_GENERATION_DEBOUNCE_MS);
  }

  function playSound(type) {
    if (soundEnabled) PlaySound(type);
  }
  function openFile(name) {
    OpenFile(name);
  }

  function copyDisplayUrl() {
    navigator.clipboard.writeText(displayUrl);
    toast("Copied!", "success");
  }

  function copySenderUrl() {
    navigator.clipboard.writeText(senderUrl);
    toast("Link copied!", "success");
  }

  async function resetAll() {
    playSound("click");
    await ResetApp();
    connectionState = "IDLE";
    qrImage = "";
    serverUrl = "";
    senderUrl = "";
    showSenderDialog = false;
    senderFiles = [];
    transferHistory = [];
    sessionLog = [];
    resetTransferStats();
    progress = {
      active: false,
      filename: "",
      percent: 0,
      speed: "0 MB/s",
      received: "0.00 MB",
      total: "0.00 MB",
      timeRemaining: "—",
      totalTime: "0s",
      speedColor: "#ffb000",
    };
    lastLoaded = 0;
    lastProgressTime = 0;
  }

  async function changeSavePath() {
    playSound("click");
    const result = await SetSavePath();
    if (result === "Cancelled") {
      toast("Folder selection cancelled", "info");
      return;
    }
    if (result.startsWith("Error:")) {
      // Detail toast already came from the server_error event.
      connectionState = "DISCONNECTED";
      return;
    }
    serverUrl = result;
    generateQR(result);
    savePath = await GetSavePath();
    connectionState = "WAITING";
    toast("📁 Save path updated", "success");
  }

  async function handleDisconnectReset() {
    await resetAll();
    mode = "RECEIVE";
    await initReceiver();
  }

  // ── Settings Logic ─────────────────────────────────
  async function saveSettings() {
    playSound("click");
    settings.maxFileSizeMB = Number(settings.maxFileSizeMB) || 0;
    // @ts-ignore - Wails generated models expect class instance, runtime accepts plain object
    await SaveTransferSettings(settings);
    settingsDirty = false;
    toast("Settings saved", "success");
  }

  // Drag & drop
  function handleDragEnter(e) {
    e.preventDefault();
    e.stopPropagation();
    dragCounter += 1;
    isDragOver = true;
  }
  function handleDragOver(e) {
    e.preventDefault();
    e.stopPropagation();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
  }
  function handleDragLeave(e) {
    e.preventDefault();
    e.stopPropagation();
    dragCounter -= 1;
    if (dragCounter <= 0) {
      dragCounter = 0;
      isDragOver = false;
    }
  }
  function extractDropPaths(fileList) {
    if (!fileList) return [];
    const paths = [];
    for (let i = 0; i < fileList.length; i++) {
      const f = fileList[i];
      if (f.path) paths.push(f.path);
    }
    return paths;
  }

  function handleDrop(e) {
    e.preventDefault();
    e.stopPropagation();
    dragCounter = 0;
    isDragOver = false;
    if (dropGuard) return;

    // HTML5 dataTransfer may or may not expose the non-standard .path property.
    // If it does, take it and lock the guard so the native handler skips.
    // If it doesn't, release the guard — the Wails native OnFileDrop is authoritative.
    const paths = extractDropPaths(e.dataTransfer?.files);
    if (paths.length === 0) return; // defer to native handler

    dropGuard = true;
    setTimeout(() => { dropGuard = false; }, 500);
    mode = "SEND";
    sendSelectedFiles(paths);
  }

  function handleDropZoneFiles(fileList) {
    const paths = extractDropPaths(fileList);
    if (paths.length === 0) return;
    mode = "SEND";
    sendSelectedFiles(paths);
  }

  function handleNativeDrop(filePaths) {
    if (!filePaths || filePaths.length === 0 || dropGuard) return;
    dropGuard = true;
    setTimeout(() => { dropGuard = false; }, 500);
    mode = "SEND";
    sendSelectedFiles(filePaths);
  }

  $: displayUrl = serverUrl.replace(/\/\?token=.*$/, "");
</script>

<svelte:window
  on:mousemove={handleMouseMove}
  on:dragenter={handleDragEnter}
  on:dragover={handleDragOver}
  on:dragleave={handleDragLeave}
  on:drop={handleDrop}
/>

  <!-- Incoming transfer requests are now approved immediately by the
       receiver (Ask First = one-shot approval, no modal). The
       `transfer_request` event still arrives and is logged in the
       activity panel; `transferRequest` holds the latest request for
       that log entry only. -->

{#if showSplash}
  <SplashScreen on:done={() => (showSplash = false)} />
{/if}

<div
  class="app-dropzone"
  data-file-drop-target
  on:dragenter={handleDragEnter}
  on:dragover={handleDragOver}
  on:drop={handleDrop}
  on:dragleave={handleDragLeave}
>
  <div
    class="drop-overlay"
    class:drop-overlay--visible={isDragOver}
    on:dragenter|stopPropagation
    on:dragover|stopPropagation
    on:dragleave|stopPropagation
    on:drop|stopPropagation
  >
    <div class="drop-message">[ DROP → INITIATE_SEND ]</div>
  </div>

  <div class="toast-rack" aria-live="polite">
    {#each toasts as t (t.id)}
      <div class="toast toast--{t.type}">{t.msg}</div>
    {/each}
  </div>

  {#if showUpdateBanner}
    <div class="update-banner" role="alert">
      <span class="update-banner__icon">🆕</span>
      <span class="update-banner__text">
        <strong>{updateInfo.latestVersion}</strong> is available
        {#if updateInfo.releaseNotes}
          &mdash; {updateInfo.releaseNotes.slice(0, 80)}&hellip;
        {/if}
      </span>
      <button
        class="nb-btn nb-btn--primary update-banner__cta"
        on:click={() => BrowserOpenURL(updateInfo.releaseUrl)}
      >Download</button>
      <button
        class="update-banner__dismiss"
        aria-label="Dismiss update notification"
        on:click={() => (updateDismissed = true)}
      >&times;</button>
    </div>
  {/if}

  <div id="app" class="nb-theme">
    <TopNavBar
      activeTab={mode.toLowerCase()}
      networkStatus={connectionState.toLowerCase()}
      serverUrl={displayUrl}
      appVersion={appVersion}
      on:tabChange={({ detail }) => switchMode(detail.tab.toUpperCase())}
      on:settings={() => switchMode('SETTINGS')}
      on:reset={handleDisconnectReset}
    />

    <main class="main-content">
      {#if mode === "RECEIVE"}
        <ReceiveView
          {connectionState}
          {serverUrl}
          {qrImage}
          {displayUrl}
          {receivedFiles}
          {transferStats}
          {transferStatsNow}
          {transferSpeeds}
          {activeSpeedDirection}
          {transferHistory}
          {sessionLog}
          {formatSize}
          {formatDuration}
          {formatTransferTime}
          {fileIcon}
          on:openFile={({ detail }) => openFile(detail.name)}
          on:disconnectReset={handleDisconnectReset}
          on:copyUrl={copyDisplayUrl}
        />
      {:else if mode === "SEND"}
        <SendView
          {senderFiles}
          {showSenderDialog}
          {qrImage}
          {senderUrl}
          {transferStats}
          {transferStatsNow}
          {transferSpeeds}
          {activeSpeedDirection}
          {transferHistory}
          {sessionLog}
          {formatSize}
          {formatDuration}
          {formatTransferTime}
          on:dropped={({ detail }) => handleDropZoneFiles(detail.files)}
          on:filesSelected={({ detail }) => handleDropZoneFiles(detail.files)}
          on:requestPicker={startSend}
          on:closeSession={() => (showSenderDialog = false)}
          on:copyUrl={copySenderUrl}
        />
      {:else if mode === "SETTINGS"}
        <SettingsView
          {settings}
          {theme}
          {soundEnabled}
          {savePath}
          {toast}
          bind:dirty={settingsDirty}
          on:changeTheme={({ detail }) => applyTheme(detail.theme)}
          on:toggleTheme={toggleTheme}
          on:changeSavePath={changeSavePath}
          on:saveSettings={saveSettings}
          on:toggleSound={({ detail }) => {
            soundEnabled = detail.enabled;
            localStorage.setItem("beamsync_sound", soundEnabled.toString());
            playSound("click");
          }}
        />
      {:else if mode === "ABOUT"}
        <div class="mode-wrapper about-layout" in:fly={{ y: 15, duration: 250 }}>
          <div class="about-card">
            <div class="about-header">
              <div class="logo-box">
                <img src={logoImg} class="about-logo" alt="BeamSync Logo" />
              </div>
              <div class="about-title">
                <h1>BEAMSYNC</h1>
                <span class="version-badge">{appVersion}</span>
              </div>
            </div>

            <p class="about-desc">
              Fast, token-secured file transfers over your local network. No
              cloud. No accounts.
            </p>

            <div class="about-tags">
              <span class="nb-badge nb-badge--info">LAN ONLY</span>
              <span class="nb-badge nb-badge--success">ZERO CLOUD</span>
            </div>
          </div>

          <div class="developer-card">
            <div class="dev-header">
              <h3>SYSTEM ARCHITECT</h3>
            </div>
            <div class="dev-body">
              <span class="dev-name">Pranav Agarkar</span>
              <div class="about-links">
                <button
                  class="nb-btn nb-btn--primary"
                  on:click={() => openLink("https://github.com/PranavAgarkar07")}
                  >GITHUB</button
                >
                <button
                  class="nb-btn nb-btn--secondary"
                  on:click={() =>
                    openLink("https://pranavagarkar07.github.io/portfolio-svelte/")}
                  >PORTFOLIO</button
                >
              </div>
            </div>
          </div>
        </div>
      {/if}
    </main>
  </div>

  {#if showTickAnim}
    <TransferComplete
      show={true}
      fileCount={lastBatchCount}
      on:dismiss={() => (showTickAnim = false)}
    />
  {/if}

  <!-- ── Global floating progress overlay ─────────────────────────────── -->
  <!-- Visible in any tab (RECEIVE or SEND) while a transfer is active -->
  {#if progress.active}
    <div class="progress-float" in:fly={{ y: 20, duration: 200 }}>
      <div class="progress-float__header">
        <span class="progress-float__label">
          {mode === 'SEND' ? 'DOWNLOADING' : 'UPLOADING'}
        </span>
        <span class="progress-float__filename">{progress.filename}</span>
        <span class="progress-float__pct" style="color: {progress.speedColor}">
          {progress.percent >= 0 ? progress.percent + '%' : '▶'}
        </span>
      </div>
      <div class="progress-float__bar-track">
        <div
          class="progress-float__bar-fill"
          style="width: {progress.percent >= 0 ? progress.percent : 100}%; background: {progress.speedColor}; opacity: {progress.percent >= 0 ? 1 : 0.4};"
        ></div>
      </div>
      <div class="progress-float__stats">
        <span>{progress.speed}</span>
        <span>{progress.received} / {progress.total}</span>
        <span>ETA {progress.timeRemaining}</span>
      </div>
    </div>
  {/if}
</div>

<style>
  /*
   * Local App.svelte styles for new layout composition
   * All design systems tokens are global and handled by app.css/tokens.css
   */
  .app-dropzone {
    width: 100vw;
    height: 100vh;
    position: relative;
  }

  .drop-overlay {
    position: fixed;
    inset: 0;
    z-index: 1000;
    background: rgba(0, 0, 0, 0.85);
    display: flex;
    align-items: center;
    justify-content: center;
    border: 4px dashed var(--nb-primary);
    opacity: 0;
    visibility: hidden;
    transition: opacity 0.12s ease, visibility 0.12s ease;
    pointer-events: none;
  }
  .drop-overlay--visible {
    opacity: 1;
    visibility: visible;
  }

  /* ── Global floating transfer progress card ─────────────────────────── */
  .progress-float {
    position: fixed;
    bottom: 24px;
    right: 24px;
    z-index: 5000;
    width: 320px;
    background: var(--nb-surface);
    border: 2px solid var(--nb-border-color);
    box-shadow: 6px 6px 0px var(--nb-shadow-color, #08101E);
    padding: 14px 16px;
    font-family: var(--nb-font-mono, 'Space Mono', monospace);
  }

  .progress-float__header {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 10px;
    min-width: 0;
  }

  .progress-float__label {
    font-family: var(--nb-font-display, 'Syne', sans-serif);
    font-size: 10px;
    font-weight: 800;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: var(--nb-primary);
    white-space: nowrap;
    flex-shrink: 0;
    background: var(--nb-primary);
    color: #fff;
    padding: 2px 6px;
  }

  .progress-float__filename {
    font-size: 12px;
    font-weight: 700;
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .progress-float__pct {
    font-family: var(--nb-font-display, 'Syne', sans-serif);
    font-size: 16px;
    font-weight: 800;
    flex-shrink: 0;
  }

  .progress-float__bar-track {
    height: 10px;
    background: var(--nb-bg);
    border: 2px solid var(--nb-border-color);
    overflow: hidden;
    margin-bottom: 10px;
  }

  .progress-float__bar-fill {
    height: 100%;
    transition: width 0.2s linear;
  }

  .progress-float__stats {
    display: flex;
    gap: 12px;
    font-size: 11px;
    font-weight: 700;
    color: var(--nb-text-muted);
    flex-wrap: wrap;
  }

  .drop-message {
    background: var(--nb-surface);
    border: var(--nb-border-lg);
    font-size: var(--nb-text-2xl);
    font-weight: var(--nb-fw-bold);
    padding: var(--nb-space-4) var(--nb-space-6);
    box-shadow: var(--nb-shadow-lg);
  }

  /* Main Nav/Content Setup */
  #app {
    display: flex;
    flex-direction: column;
    height: 100%;
  }

  .main-content {
    flex: 1;
    overflow-y: auto;
    padding: var(--nb-space-6) var(--nb-space-8);
    display: flex;
    flex-direction: column;
    align-items: center;
  }

  /* Shared mode layouts */
  .about-layout,
  .send-layout {
    width: 100%;
    max-width: 800px;
    display: flex;
    flex-direction: column;
    gap: var(--nb-space-6);
  }

  .save-path-row {
    font-size: var(--nb-text-sm);
    font-family: var(--nb-font-mono);
    font-weight: 700;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--nb-space-3);
    background: var(--nb-surface);
    border: var(--nb-border-lg);
    border-style: dashed;
    padding: var(--nb-space-3) var(--nb-space-4);
  }

  .save-path-val {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--nb-text-muted);
  }

  .save-path-val {
    flex: 1;
    min-width: 0;
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-xs);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  /* About Layout */
  .about-layout {
    display: flex;
    flex-direction: column;
    gap: var(--nb-space-6);
    margin-top: var(--nb-space-5);
    max-width: 600px;
    width: 100%;
    margin-left: auto;
    margin-right: auto;
  }

  .about-card {
    background: var(--nb-surface);
    border: var(--nb-border-lg);
    box-shadow: 6px 6px 0px var(--nb-shadow-color);
    padding: var(--nb-space-6);
    display: flex;
    flex-direction: column;
    gap: var(--nb-space-4);
  }

  .about-header {
    display: flex;
    align-items: center;
    gap: var(--nb-space-4);
    border-bottom: var(--nb-border-md);
    padding-bottom: var(--nb-space-4);
  }

  .logo-box {
    background: #000000;
    border: var(--nb-border-lg);
    box-shadow: 4px 4px 0px var(--nb-shadow-color);
    padding: var(--nb-space-1);
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .about-logo {
    width: 64px;
    height: 64px;
    display: block;
  }

  .about-title {
    display: flex;
    flex-direction: row;
    gap: var(--nb-space-3);
    align-items: center;
  }

  .about-title h1 {
    margin: 0;
    font-family: var(--nb-font-display);
    font-weight: 800;
    font-size: 2rem;
    line-height: 1;
  }

  .version-badge {
    background: var(--nb-primary);
    color: var(--nb-primary-text);
    padding: 4px 8px;
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-sm);
    font-weight: 800;
    border: var(--nb-border-md);
  }

  .about-desc {
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-sm);
    line-height: 1.6;
    margin: 0;
    color: var(--nb-text-muted);
  }

  .about-tags {
    display: flex;
    gap: var(--nb-space-2);
    margin-top: var(--nb-space-3);
  }

  .developer-card {
    background: var(--nb-bg);
    border: var(--nb-border-lg);
    box-shadow: 4px 4px 0px var(--nb-shadow-color);
    display: flex;
    flex-direction: column;
  }

  .dev-header {
    background: var(--nb-primary);
    border-bottom: var(--nb-border-lg);
    padding: var(--nb-space-2) var(--nb-space-4);
  }

  .dev-header h3 {
    margin: 0;
    font-family: var(--nb-font-display);
    font-weight: 800;
    font-size: var(--nb-text-sm);
    letter-spacing: 0.05em;
    color: var(--nb-primary-text);
  }

  .dev-body {
    padding: var(--nb-space-4);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--nb-space-4);
  }

  .dev-name {
    font-weight: var(--nb-fw-bold);
    font-size: var(--nb-text-lg);
    font-family: var(--nb-font-display);
  }

  .about-links {
    display: flex;
    gap: var(--nb-space-3);
  }
</style>
