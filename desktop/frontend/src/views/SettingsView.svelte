<script>
  /**
   * SettingsView — SETTINGS mode of BeamSync.
   *
   * Extracted verbatim from App.svelte (Phase 5, Plan 05-07, SVE-04).
   * Presentation only: every Wails call stays in the App shell.
   *
   * Events dispatched (12 total, per UI-SPEC contract):
   *   - changeTheme     → shell calls applyTheme()
   *   - toggleTheme     → shell calls toggleTheme()
   *   - changeSavePath  → shell calls changeSavePath()
   *   - settingsMode    → shell updates settings.mode (two-way via prop)
   *   - addTrustedDevice
   *   - removeTrustedDevice
   *   - updateDeviceName
   *   - addBlockedDevice
   *   - removeBlockedDevice
   *   - addBlockedExt
   *   - removeBlockedExt
   *   - toggleSound     → shell updates localStorage + plays sound
   *   - saveSettings    → shell calls saveSettings()
   *
   * No visual change: markup, class names, copy strings and tokens are
   * identical to the block this component replaced.
   */
  import { createEventDispatcher } from "svelte";
  import { fly } from "svelte/transition";
  import { isValidIPv4 } from "../lib/utils.js";

  export let settings = {
    mode: "ask_first",
    maxFileSizeMB: 0,
    blockedExtensions: [],
    trustedDevices: [],
    blockedDevices: [],
  };
  export let theme = "light";
  export let soundEnabled = true;
  export let savePath = "";
  export let dirty = false;

  // Shell callback for user-facing validation toasts (shell owns toast state)
  export let toast = (_msg, _type) => {};

  // Local state for device/extension inputs
  let newTrustedIP = "";
  let newTrustedName = "";
  let newBlockedIP = "";
  let newBlockedName = "";
  let newBlockedExt = "";

  const dispatch = createEventDispatcher();

  // Device/extension CRUD logic (moved from App.svelte)
  function upsertDevice(listName, ip, friendlyName) {
    const trimmedIP = ip.trim();
    const trimmedName = friendlyName.trim() || trimmedIP;
    if (!trimmedIP) return false;
    if (!isValidIPv4(trimmedIP)) {
      toast("Enter a valid IPv4 address", "error");
      return false;
    }
    if (settings[listName].length >= 50) {
      toast("Device list limit reached", "warn");
      return false;
    }
    if (settings[listName].find((device) => device.ip === trimmedIP)) {
      toast("Device already exists", "warn");
      return false;
    }
    settings[listName] = [...settings[listName], { ip: trimmedIP, friendlyName: trimmedName }];
    dirty = true;
    return true;
  }

  function updateDeviceName(listName, ip, friendlyName) {
    settings[listName] = settings[listName].map((device) =>
      device.ip === ip ? { ...device, friendlyName: friendlyName.trim() || ip } : device
    );
    dirty = true;
  }

  function addTrustedDevice() {
    if (upsertDevice("trustedDevices", newTrustedIP, newTrustedName)) {
      newTrustedIP = "";
      newTrustedName = "";
      dispatch("addTrustedDevice", { ip: newTrustedIP, friendlyName: newTrustedName });
    }
  }

  function removeTrustedDevice(ip) {
    settings.trustedDevices = settings.trustedDevices.filter(d => d.ip !== ip);
    dirty = true;
    dispatch("removeTrustedDevice", { ip });
  }

  function addBlockedDevice() {
    if (upsertDevice("blockedDevices", newBlockedIP, newBlockedName)) {
      newBlockedIP = "";
      newBlockedName = "";
      dispatch("addBlockedDevice", { ip: newBlockedIP, friendlyName: newBlockedName });
    }
  }

  function removeBlockedDevice(ip) {
    settings.blockedDevices = settings.blockedDevices.filter(d => d.ip !== ip);
    dirty = true;
    dispatch("removeBlockedDevice", { ip });
  }

  function addBlockedExt() {
    let ext = newBlockedExt.trim().toLowerCase();
    if (!ext) return;
    if (!ext.startsWith(".")) ext = "." + ext;
    if (!settings.blockedExtensions.includes(ext)) {
      settings.blockedExtensions = [...settings.blockedExtensions, ext];
      dirty = true;
      dispatch("addBlockedExt", { ext });
    }
    newBlockedExt = "";
  }

  function removeBlockedExt(ext) {
    settings.blockedExtensions = settings.blockedExtensions.filter(e => e !== ext);
    dirty = true;
    dispatch("removeBlockedExt", { ext });
  }

  // Watch for external settings changes (e.g., shell sync after save)
  $: {
    // Reset dirty flag if settings object reference changes from shell
    // This is a no-op for render-identical; kept for future shell sync logic
  }
</script>

<div class="mode-wrapper" in:fly={{ y: 15, duration: 250 }}>
  <div class="nb-card" style="padding: 2rem;">
    <h2 style="margin-top: 0;">Transfer Settings</h2>

    <div style="margin-bottom: 2rem;">
      <h3 style="display:flex; align-items:center; gap:0.5rem;">Appearance <span class="nb-badge" style="font-size:0.65rem;">{theme === 'dark' ? '🌙 DARK' : '☀️ LIGHT'}</span></h3>
      <div style="display: flex; gap: 0.75rem; align-items: center; flex-wrap: wrap; border: 2px solid var(--nb-border-color); background: var(--nb-bg); padding: 1rem;">
        <span style="font-weight:700; font-family: var(--nb-font-display); font-size:0.85rem; letter-spacing:0.04em; text-transform:uppercase;">Theme</span>
        <div role="group" aria-label="Theme switcher" style="display:flex; border:3px solid var(--nb-border-color); box-shadow:4px 4px 0 var(--nb-border-color); overflow:hidden;">
          <button
            class="theme-opt"
            aria-pressed={theme === 'light'}
            on:click={() => dispatch("changeTheme", { theme: 'light' })}
            style="padding:0.6rem 1.4rem; font-family:var(--nb-font-display); font-weight:800; font-size:0.85rem; letter-spacing:0.04em; text-transform:uppercase; border:none; border-right:3px solid var(--nb-border-color); cursor:pointer; background:{theme === 'light' ? 'var(--nb-primary)' : 'var(--nb-surface)'}; color:{theme === 'light' ? '#fff' : 'var(--nb-text)'}; transition: background 120ms ease;"
          >☀️ LIGHT</button>
          <button
            class="theme-opt"
            aria-pressed={theme === 'dark'}
            on:click={() => dispatch("changeTheme", { theme: 'dark' })}
            style="padding:0.6rem 1.4rem; font-family:var(--nb-font-display); font-weight:800; font-size:0.85rem; letter-spacing:0.04em; text-transform:uppercase; border:none; cursor:pointer; background:{theme === 'dark' ? 'var(--nb-primary)' : 'var(--nb-surface)'}; color:{theme === 'dark' ? '#fff' : 'var(--nb-text)'}; transition: background 120ms ease;"
          >🌙 DARK</button>
        </div>
        <button class="nb-btn nb-btn--ghost" style="margin-left:auto; padding:0.4rem 0.8rem; font-size:0.8rem;" on:click={() => dispatch("toggleTheme")} aria-label="Toggle theme">TOGGLE</button>
        <span style="font-size:0.75rem; color:var(--nb-text-muted); font-family:var(--nb-font-mono);">Stored in localStorage</span>
      </div>
    </div>

    <div style="margin-bottom: 2rem;">
      <h3>Save Location</h3>
      <div style="display: flex; gap: 0.5rem; align-items: center; border: 2px solid var(--nb-border-color); padding: 0.5rem; background: var(--nb-bg);">
        <span class="nb-badge" style="background: var(--nb-border-color); color: var(--nb-surface);">Path</span>
        <span style="flex: 1; word-break: break-all; font-family: monospace;">{savePath || "Default"}</span>
        <button class="nb-btn nb-btn--ghost nb-btn--sm" on:click={() => dispatch("changeSavePath")} style="padding: 0.25rem 0.5rem;">CHANGE</button>
      </div>
      <p style="color: var(--nb-text-muted); font-size: 0.8rem; margin-top: 0.5rem;">Changing the save location will temporarily restart the receiver.</p>
    </div>

    <div style="margin-bottom: 2rem;">
      <h3>Transfer Mode</h3>
      {#each [{v: "ask_first", l: "Ask First"}, {v: "accept_all", l: "Accept All"}, {v: "trusted_only", l: "Trusted Only"}, {v: "block_all", l: "Block All"}] as opt}
        <label style="display: block; margin: 0.5rem 0;">
          <input type="radio" bind:group={settings.mode} value={opt.v} on:change={() => { dirty = true; dispatch("settingsMode", { value: opt.v }); }}> {opt.l}
        </label>
      {/each}
    </div>

    <div style="margin-bottom: 2rem;">
      <h3>Devices</h3>
      <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 1rem;">
        <section style="border: 2px solid var(--nb-border-color); background: var(--nb-bg); padding: 1rem;">
          <div style="display: flex; justify-content: space-between; align-items: center; gap: 1rem; margin-bottom: 0.75rem;">
            <h4 style="margin: 0;">Trusted Devices</h4>
            <span class="nb-badge">{settings.trustedDevices.length}/50</span>
          </div>
          <div style="display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto; gap: 0.5rem; margin-bottom: 0.75rem;">
            <input class="nb-input" bind:value={newTrustedIP} placeholder="192.168.1.42">
            <input class="nb-input" bind:value={newTrustedName} placeholder="Phone">
            <button class="nb-btn nb-btn--secondary nb-btn--sm" on:click={addTrustedDevice}>ADD</button>
          </div>
          {#if settings.trustedDevices.length === 0}
            <p style="margin: 0; color: var(--nb-text-muted); font-size: 0.85rem;">No trusted devices yet. Devices you approve can appear here.</p>
          {:else}
            <div style="display: grid; gap: 0.5rem;">
              {#each settings.trustedDevices as device}
                <div style="display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0.5rem; align-items: center; border: 2px solid var(--nb-border-color); background: var(--nb-surface); padding: 0.75rem;">
                  <div style="min-width: 0;">
                    <input class="nb-input" value={device.friendlyName || device.ip} on:change={(e) => updateDeviceName("trustedDevices", device.ip, e.currentTarget.value)} style="width: 100%; margin-bottom: 0.4rem;">
                    <div style="font-family: monospace; color: var(--nb-text-muted); font-size: 0.8rem;">{device.ip}</div>
                  </div>
                  <button class="nb-btn nb-btn--ghost nb-btn--sm" on:click={() => removeTrustedDevice(device.ip)}>REMOVE</button>
                </div>
              {/each}
            </div>
          {/if}
        </section>

        <section style="border: 2px solid var(--nb-border-color); background: var(--nb-bg); padding: 1rem;">
          <div style="display: flex; justify-content: space-between; align-items: center; gap: 1rem; margin-bottom: 0.75rem;">
            <h4 style="margin: 0;">Blocked Devices</h4>
            <span class="nb-badge">{settings.blockedDevices.length}/50</span>
          </div>
          <div style="display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) auto; gap: 0.5rem; margin-bottom: 0.75rem;">
            <input class="nb-input" bind:value={newBlockedIP} placeholder="192.168.1.99">
            <input class="nb-input" bind:value={newBlockedName} placeholder="Unknown laptop">
            <button class="nb-btn nb-btn--secondary nb-btn--sm" on:click={addBlockedDevice}>ADD</button>
          </div>
          {#if settings.blockedDevices.length === 0}
            <p style="margin: 0; color: var(--nb-text-muted); font-size: 0.85rem;">No blocked devices yet. Rejected devices can be added here.</p>
          {:else}
            <div style="display: grid; gap: 0.5rem;">
              {#each settings.blockedDevices as device}
                <div style="display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 0.5rem; align-items: center; border: 2px solid var(--nb-border-color); background: var(--nb-surface); padding: 0.75rem;">
                  <div style="min-width: 0;">
                    <input class="nb-input" value={device.friendlyName || device.ip} on:change={(e) => updateDeviceName("blockedDevices", device.ip, e.currentTarget.value)} style="width: 100%; margin-bottom: 0.4rem;">
                    <div style="font-family: monospace; color: var(--nb-text-muted); font-size: 0.8rem;">{device.ip}</div>
                  </div>
                  <button class="nb-btn nb-btn--ghost nb-btn--sm" on:click={() => removeBlockedDevice(device.ip)}>REMOVE</button>
                </div>
              {/each}
            </div>
          {/if}
        </section>
      </div>
    </div>

    <div style="margin-bottom: 2rem;">
      <h3>Blocked Extensions</h3>
      <div style="display: flex; gap: 0.75rem;">
        <input class="nb-input" bind:value={newBlockedExt} placeholder=".exe" style="flex: 1;">
        <button class="nb-btn nb-btn--secondary" on:click={addBlockedExt}>ADD</button>
      </div>
      <div style="margin-top: 0.5rem;">
        {#each settings.blockedExtensions as ext}
          <span class="nb-badge" role="button" tabindex="0" on:click={() => removeBlockedExt(ext)} on:keydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); removeBlockedExt(ext); } }} style="cursor: pointer;">{ext} ✕</span>
        {/each}
      </div>
    </div>

    <div style="margin-bottom: 2rem;">
      <h3>Application Sounds</h3>
      <label style="display: flex; gap: 0.75rem; align-items: center; margin-bottom: 1.75rem; cursor: pointer; font-size: 1rem; font-weight: 600;">
        <input type="checkbox" bind:checked={soundEnabled} on:change={() => { dispatch("toggleSound", { enabled: soundEnabled }); }} style="width: 20px; height: 20px; accent-color: var(--nb-primary); border: 2px solid var(--nb-border-color);">
        Enable application sound effects
      </label>
    </div>

    {#if dirty}
      <button class="nb-btn nb-btn--primary" on:click={() => dispatch("saveSettings")}>SAVE SETTINGS</button>
    {/if}
  </div>
</div>

<style>
  .nb-card {
    background: var(--nb-surface);
    border: var(--nb-border-lg);
    box-shadow: 6px 6px 0px var(--nb-shadow-color);
    padding: var(--nb-space-6);
  }

  .nb-card h2 {
    margin-top: 0;
    font-family: var(--nb-font-display);
    font-size: var(--nb-text-xl);
    font-weight: 800;
  }

  .nb-card h3 {
    font-family: var(--nb-font-display);
    font-size: var(--nb-text-md);
    font-weight: 700;
    margin-bottom: var(--nb-space-3);
  }

  .nb-card h4 {
    font-family: var(--nb-font-display);
    font-size: var(--nb-text-sm);
    font-weight: 700;
    margin: 0;
  }

  .nb-input {
    background: var(--nb-bg);
    border: var(--nb-border-md);
    padding: var(--nb-space-2) var(--nb-space-3);
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-sm);
    color: var(--nb-text);
    outline: none;
    transition: border-color 120ms ease;
  }

  .nb-input:focus {
    border-color: var(--nb-primary);
  }

  .nb-btn {
    font-family: var(--nb-font-display);
    font-size: var(--nb-text-sm);
    font-weight: 700;
    padding: var(--nb-space-2) var(--nb-space-4);
    border: 2px solid transparent;
    cursor: pointer;
    transition: all 120ms ease;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .nb-btn--ghost {
    background: transparent;
    border-color: transparent;
    color: var(--nb-text);
  }

  .nb-btn--ghost:hover {
    background: var(--nb-bg);
  }

  .nb-btn--secondary {
    background: var(--nb-secondary);
    border-color: var(--nb-border-color);
    color: var(--nb-secondary-text);
  }

  .nb-btn--secondary:hover {
    filter: brightness(1.1);
  }

  .nb-btn--primary {
    background: var(--nb-primary);
    border-color: var(--nb-border-color);
    color: #fff;
  }

  .nb-btn--primary:hover {
    filter: brightness(1.1);
  }

  .nb-btn--sm {
    padding: var(--nb-space-1) var(--nb-space-2);
    font-size: var(--nb-text-xs);
  }

  .nb-badge {
    display: inline-block;
    font-family: var(--nb-font-mono);
    font-size: var(--nb-text-xs);
    font-weight: 700;
    padding: 0.25rem 0.5rem;
    background: var(--nb-bg);
    border: 1px solid var(--nb-border-color);
    border-radius: 4px;
    color: var(--nb-text);
  }

  /* theme-opt buttons carry all styling inline; class retained for
     render-identical markup (no CSS rule needed here) */
</style>
