package main

import (
	"beamsync"
	"beamsync/audio"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed sounds/*.wav
var soundFS embed.FS

//go:embed wails.json
var wailsJSONData []byte

const eventChanCapacity = 512

// fallbackVersion is shown when the product version cannot be read from
// wails.json. It is deliberately NOT a real version number: claiming a
// specific version that was never read is worse than admitting the version is
// unknown, and it keeps the fallback distinguishable from a successful parse.
const fallbackVersion = "v0.0.0-unknown"

// App struct
type App struct {
	eventChan    chan EventData
	eventsClosed chan struct{}
	shutdownOnce sync.Once //nolint:unused // used in shutdown

	// stateMu guards appRef, ctx, audio and version. Wails runs ServiceStartup
	// on one goroutine while the frontend already calls GetVersion/PlaySound on
	// others, so these fields are written and read concurrently.
	stateMu sync.RWMutex
	appRef  *application.App
	ctx     context.Context
	audio   *audio.AudioEngine
	version string

	// serverMu guards serverApp, senderApp and lastSavePath. Wails dispatches
	// every bound-method call on its own goroutine, so these are read and
	// written concurrently by the UI and by background work.
	serverMu     sync.Mutex
	serverApp    *beamsync.HTTPServer
	senderApp    *beamsync.HTTPServer
	lastSavePath string

	// endpointMu guards currentIP/currentPort/currentToken. They are written
	// from three different goroutines (processEvents, startIPMonitor, and the
	// Wails call handlers) and read from others, so without this lock the QR
	// URL can observe a half-updated endpoint.
	endpointMu   sync.RWMutex
	currentIP    string
	currentPort  string
	currentToken string

	// ipResolver overrides LAN IP detection. It exists as a test seam for the
	// IP-change handling; nil means "use the real detector".
	ipResolver func() string

	// ipMonitorStop stops the IP monitor goroutine. The Wails context is the
	// normal stop signal; this channel lets the monitor also be stopped
	// explicitly (shutdown, tests).
	ipMonitorStop chan struct{}

	// ipPollInterval is how often startIPMonitor checks for an address change.
	// It is a field so a test can shorten the interval and exercise the real
	// monitor instead of a copy of it.
	ipPollInterval time.Duration

	// urlChangedHook observes published share URLs. It exists as a test seam:
	// the real publish path goes through the Wails runtime, which a unit test
	// cannot observe. nil means "no observation".
	urlChangedHook func(string)
}

// wailsContext returns the Wails runtime context, or nil before startup.
func (a *App) wailsContext() context.Context {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.ctx
}

// setWailsContext stores the Wails runtime context.
func (a *App) setWailsContext(ctx context.Context) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.ctx = ctx
}

// wailsApp returns the application handle, or nil before it is created.
func (a *App) wailsApp() *application.App {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.appRef
}

// setWailsApp stores the application handle used for events and dialogs.
func (a *App) setWailsApp(app *application.App) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.appRef = app
}

// audioEngine returns the audio engine, or nil before startup.
func (a *App) audioEngine() *audio.AudioEngine {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.audio
}

// setAudioEngine stores the audio engine.
func (a *App) setAudioEngine(engine *audio.AudioEngine) {
	a.stateMu.Lock()
	a.audio = engine
	a.stateMu.Unlock()
}

// versionString returns the app version.
func (a *App) versionString() string {
	a.stateMu.RLock()
	defer a.stateMu.RUnlock()
	return a.version
}

// setVersion stores the app version.
func (a *App) setVersion(version string) {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	a.version = version
}

// receiverServer returns the running receiver server, if any.
func (a *App) receiverServer() *beamsync.HTTPServer {
	a.serverMu.Lock()
	defer a.serverMu.Unlock()
	return a.serverApp
}

// senderServer returns the running sender server, if any.
func (a *App) senderServer() *beamsync.HTTPServer {
	a.serverMu.Lock()
	defer a.serverMu.Unlock()
	return a.senderApp
}

// setReceiverServer installs (or clears) the receiver server.
func (a *App) setReceiverServer(s *beamsync.HTTPServer) {
	a.serverMu.Lock()
	a.serverApp = s
	a.serverMu.Unlock()
}

// setSenderServer installs (or clears) the sender server.
func (a *App) setSenderServer(s *beamsync.HTTPServer) {
	a.serverMu.Lock()
	a.senderApp = s
	a.serverMu.Unlock()
}

// stopReceiver shuts the receiver down and clears it, returning the shutdown
// error. The server is taken and cleared under the lock, then shut down
// outside it so a slow shutdown cannot block other callers.
//
// The field is cleared DIRECTLY under the lock: calling setReceiverServer
// here would re-lock the same non-reentrant mutex and deadlock.
func (a *App) stopReceiver() error {
	a.serverMu.Lock()
	srv := a.serverApp
	a.serverApp = nil
	a.serverMu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown()
}

// stopSender shuts the sender down and clears it, returning the shutdown error.
//
// The field is cleared DIRECTLY under the lock — see stopReceiver.
func (a *App) stopSender() error {
	a.serverMu.Lock()
	srv := a.senderApp
	a.senderApp = nil
	a.serverMu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown()
}

// savePath returns the active save directory.
func (a *App) savePath() string {
	a.serverMu.Lock()
	defer a.serverMu.Unlock()
	return a.lastSavePath
}

// setSavePath records the active save directory.
func (a *App) setSavePath(path string) {
	a.serverMu.Lock()
	a.lastSavePath = path
	a.serverMu.Unlock()
}

// endpointSnapshot returns a consistent read of the current endpoint.
func (a *App) endpointSnapshot() (ip, port, token string) {
	a.endpointMu.RLock()
	defer a.endpointMu.RUnlock()
	return a.currentIP, a.currentPort, a.currentToken
}

// setCurrentIP updates only the IP, leaving port and token untouched.
func (a *App) setCurrentIP(ip string) {
	a.endpointMu.Lock()
	a.currentIP = ip
	a.endpointMu.Unlock()
}

// setCurrentPortAndToken updates port and token together so a reader never
// sees a port from one transfer paired with a token from another.
func (a *App) setCurrentPortAndToken(port, token string) {
	a.endpointMu.Lock()
	a.currentPort = port
	a.currentToken = token
	a.endpointMu.Unlock()
}

// clearEndpoint resets the port and token (used when the servers stop).
func (a *App) clearEndpoint() {
	a.endpointMu.Lock()
	defer a.endpointMu.Unlock()
	a.currentPort = ""
	a.currentToken = ""
}

func (a *App) shareURL(port, token string) string {
	ip, _, _ := a.endpointSnapshot()
	if ip == "" {
		ip = getLocalIP()
	}
	return fmt.Sprintf("%s://%s:%s/?token=%s", beamsync.ServerScheme(), ip, port, token)
}

func (a *App) updateCurrentEndpoint(port, token string) {
	a.endpointMu.Lock()
	defer a.endpointMu.Unlock()
	a.currentPort = port
	if token != "" {
		a.currentToken = token
	}
	if a.currentIP == "" {
		a.currentIP = getLocalIP()
	}
}

// UpdateInfo is returned to the frontend.
type UpdateInfo struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl"`
	ReleaseNotes    string `json:"releaseNotes"`
}

// EventData holds event information
type EventData struct {
	Name string
	Data string
}

// ReceivedFile holds metadata about a file in the save directory.
type ReceivedFile struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"` // "HH:MM" local time
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{
		eventChan:     make(chan EventData, eventChanCapacity),
		eventsClosed:  make(chan struct{}),
		ipMonitorStop: make(chan struct{}),
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// CONFIG PERSISTENCE — ~/.config/beamsync/config.json
// ─────────────────────────────────────────────────────────────────────────────

type configData struct {
	SavePath         string                    `json:"savePath"`
	TransferSettings beamsync.TransferSettings `json:"transferSettings"`
}

func configPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = filepath.Join(os.TempDir(), ".config")
	}
	return filepath.Join(cfgDir, "beamsync", "config.json")
}

func loadConfig() configData {
	var cfg configData
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)

	if cfg.SavePath != "" {
		home, _ := os.UserHomeDir()
		cleanSave := filepath.Clean(cfg.SavePath)
		cleanHome := filepath.Clean(home)
		if stdruntime.GOOS == "windows" {
			// NTFS paths are case-insensitive; C:\Users\x must match c:\users\x.
			cleanSave = strings.ToLower(cleanSave)
			cleanHome = strings.ToLower(cleanHome)
		}
		// A raw string prefix would accept siblings of the home directory
		// ("/home/user-evil" against home "/home/user"), so compare on a path
		// boundary instead.
		insideHome := cleanSave == cleanHome ||
			strings.HasPrefix(cleanSave, cleanHome+string(filepath.Separator))
		if home != "" && !insideHome {
			cfg.SavePath = ""
		}
	}

	return cfg
}

func saveConfig(cfg configData) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0600)
}

func defaultSavePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "received_files"
	}
	return filepath.Join(home, "Downloads", "BeamSync")
}

func ensureSaveDir(path string) error {
	if path == "" {
		return fmt.Errorf("empty save path")
	}
	info, err := os.Stat(path)
	if err == nil && !info.IsDir() {
		backup := path + ".bin.bak"
		if err := os.Rename(path, backup); err != nil {
			// Rename failed (e.g. backup exists) — remove stray file and recreate
			_ = os.Remove(path)
			fmt.Printf("⚠️ Save path was a file, removed %s (backup %s exists)\n", path, backup)
		} else {
			fmt.Printf("⚠️ Save path was a file, moved to %s\n", backup)
		}
	}
	return os.MkdirAll(path, 0755)
}

// parseVersion extracts the product version from the embedded wails.json
// payload. It is a pure function so the version source can be unit tested
// without booting the Wails runtime (which needs a live context, audio
// device, and network access).
//
// The returned string is prefixed with "v" to match the display format.
func parseVersion(wailsJSON []byte) (string, error) {
	type wailsInfo struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	var info wailsInfo
	if err := json.Unmarshal(wailsJSON, &info); err != nil {
		return fallbackVersion, err
	}
	if info.Info.ProductVersion == "" {
		return fallbackVersion, fmt.Errorf("wails.json has no info.productVersion")
	}
	return "v" + info.Info.ProductVersion, nil
}

// parseSemver parses a "vMAJOR.MINOR.PATCH" tag into its numeric components.
// Pre-release and build suffixes are ignored because BeamSync only publishes
// plain release tags.
func parseSemver(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// isNewerVersion reports whether latest is strictly newer than current.
//
// The update banner must not offer a downgrade: the GitHub "latest" release
// can legitimately be older than the build being run (for example while a new
// version is being prepared). When either tag is not a plain semver release,
// it falls back to plain inequality so an unexpected tag format still
// surfaces an update instead of hiding one.
func isNewerVersion(current, latest string) bool {
	if current == "" || latest == "" {
		return false
	}
	cur, okCur := parseSemver(current)
	lat, okLat := parseSemver(latest)
	if !okCur || !okLat {
		return latest != current
	}
	for i := range cur {
		if lat[i] != cur[i] {
			return lat[i] > cur[i]
		}
	}
	return false
}

// initVersion reads the product version from the embedded wails.json and
// stores it on the App. It is separate from startup so the version source can
// be exercised without booting the whole runtime (goroutines, audio device,
// network).
func (a *App) initVersion() {
	version, err := parseVersion(wailsJSONData)
	if err != nil {
		fmt.Println("⚠️ Failed to parse wails.json:", err)
	}
	a.setVersion(version)
}

// ServiceStartup is called by Wails when the app starts.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.setWailsContext(ctx)

	a.initVersion()

	go a.processEvents()
	go a.startIPMonitor()
	go a.checkForUpdateAndNotify()

	a.setAudioEngine(audio.NewAudioEngine())
	if err := a.audioEngine().Init(); err != nil {
		fmt.Println("⚠️ Audio Init Failed:", err)
	} else {
		fmt.Println("🔊 Loading embedded sounds...")
		sounds := map[string]string{
			"hover":   "hover.wav",
			"click":   "click.wav",
			"blip":    "hover.wav",
			"connect": "connect.wav",
			"success": "transfer_complete.wav",
			"startup": "startup.wav",
		}
		for name, file := range sounds {
			f, err := soundFS.Open("sounds/" + file)
			if err != nil {
				fmt.Printf("⚠️ Failed to open embedded sound '%s': %v\n", file, err)
				continue
			}
			if err := a.audioEngine().LoadSoundFromStream(name, f); err != nil {
				fmt.Printf("⚠️ Failed to load sound '%s': %v\n", name, err)
			} else {
				fmt.Printf("🔊 Loaded sound: %s\n", name)
			}
		}
	}

	return nil
}

// emitNativeFileDrop forwards OS file-drop paths to the frontend.
func (a *App) emitNativeFileDrop(paths []string) {
	if len(paths) == 0 {
		return
	}
	a.safeEmit("native_file_drop", paths)
}

// emitURLChanged publishes a refreshed share URL so the desktop can update its
// QR code and copy-link.
func (a *App) emitURLChanged(url string) {
	if a.urlChangedHook != nil {
		a.urlChangedHook(url)
	}
	a.safeEmit("url_changed", url)
}

// handleIPChange reacts to a change in the host's LAN address.
//
// It stores the new address and returns the refreshed share URL that the
// desktop must publish (so the QR code and copy-link follow the new address).
// An empty string means there is nothing to publish: either the address did
// not change, or no server is listening yet (no port), in which case a
// portless URL would be worse than no update.
//
// It is separate from processEvents so the URL construction can be asserted
// directly: the event itself is emitted through the Wails runtime, which a
// unit test cannot observe.
func (a *App) handleIPChange(currentRealIP string) string {
	oldIP, oldPort, oldToken := a.endpointSnapshot()
	if oldIP == "" || oldIP == currentRealIP {
		return ""
	}
	fmt.Printf("🔄 IP Change Detected! Old: %s, New: %s\n", oldIP, currentRealIP)
	a.setCurrentIP(currentRealIP)
	if oldPort == "" {
		// No server is listening on this endpoint yet — publishing a URL
		// without a port would hand the frontend an unusable address.
		return ""
	}
	if oldToken != "" {
		return a.shareURL(oldPort, oldToken)
	}
	return fmt.Sprintf("%s://%s:%s", beamsync.ServerScheme(), currentRealIP, oldPort)
}

// processEvents handles backend events on a safe goroutine before relaying to Wails.
func (a *App) processEvents() {
	for {
		select {
		case event, ok := <-a.eventChan:
			if !ok {
				return
			}
			if event.Name == "device_connected" {
				a.pollIPChange()
			}
			if event.Name == "url_changed" || event.Name == "token_rotated" {
				if event.Data != "" {
					token := extractTokenFromURL(event.Data)
					port := extractPortFromURL(event.Data)
					if token != "" || port != "" {
						_, oldPort, oldToken := a.endpointSnapshot()
						if port == "" {
							port = oldPort
						}
						if token == "" {
							token = oldToken
						}
						a.setCurrentPortAndToken(port, token)
					}
				}
			}
			a.safeEmit(event.Name, event.Data)
		case <-a.eventsClosed:
			return
		}
	}
}

func extractTokenFromURL(raw string) string {
	idx := strings.Index(raw, "token=")
	if idx == -1 {
		return ""
	}
	rest := raw[idx+6:]
	if amp := strings.Index(rest, "&"); amp != -1 {
		rest = rest[:amp]
	}
	if hash := strings.Index(rest, "#"); hash != -1 {
		rest = rest[:hash]
	}
	return strings.TrimSpace(rest)
}

func extractPortFromURL(raw string) string {
	withoutScheme := raw
	if idx := strings.Index(raw, "://"); idx != -1 {
		withoutScheme = raw[idx+3:]
	}
	// Bracketed IPv6 literal: "[::1]" or "[::1]:8080". The host is everything
	// up to the closing bracket; the port (if any) follows it.
	if open := strings.Index(withoutScheme, "["); open != -1 {
		rest := withoutScheme[open+1:]
		closeIdx := strings.Index(rest, "]")
		if closeIdx == -1 {
			return ""
		}
		tail := rest[closeIdx+1:]
		if !strings.HasPrefix(tail, ":") {
			return ""
		}
		port := tail[1:]
		if slash := strings.Index(port, "/"); slash != -1 {
			port = port[:slash]
		}
		return port
	}
	if slash := strings.Index(withoutScheme, "/"); slash != -1 {
		withoutScheme = withoutScheme[:slash]
	}
	if colon := strings.LastIndex(withoutScheme, ":"); colon != -1 {
		return withoutScheme[colon+1:]
	}
	return ""
}

// safeEmit wraps the Wails event bridge with panic recovery.
func (a *App) safeEmit(eventName string, data interface{}) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("⚠️ safeEmit panic for event '%s': %v\n", eventName, r)
		}
	}()
	app := a.wailsApp()
	if app == nil {
		fmt.Printf("⚠️ safeEmit: Application is nil, cannot emit event '%s'\n", eventName)
		return
	}
	app.Event.Emit(eventName, data)
	fmt.Printf("✅ Event emitted: %s\n", eventName)
}

// ServiceShutdown is called by Wails when the app is closing.
func (a *App) ServiceShutdown() error {
	a.shutdown(context.Background())
	return nil
}

// shutdown releases the servers and background goroutines. It is separate
// from ServiceShutdown so tests can call it directly.
func (a *App) shutdown(_ context.Context) {
	a.shutdownOnce.Do(func() {
		if a.receiverServer() != nil {
			fmt.Println("🛑 Shutting down receiver server...")
			if err := a.stopReceiver(); err != nil {
				fmt.Println("⚠️ Server shutdown error:", err)
			}
		}
		if a.senderServer() != nil {
			fmt.Println("🛑 Shutting down sender server...")
			if err := a.stopSender(); err != nil {
				fmt.Println("⚠️ Sender shutdown error:", err)
			}
		}
		close(a.eventsClosed)
		close(a.ipMonitorStop)
	})
}

// PlaySound is exposed to the frontend.
func (a *App) PlaySound(name string) {
	if engine := a.audioEngine(); engine != nil {
		engine.Play(name)
	}
}

// GetVersion returns the app version from wails.json (single source of truth).
func (a *App) GetVersion() string {
	return a.versionString()
}

// ---------------------------------------------------------
// BRIDGE METHODS
// ---------------------------------------------------------

// makeCallback returns an EventCallback that queues events into the channel.
func (a *App) makeCallback() beamsync.EventCallback {
	return func(name string, data string) {
		// Check the quit signal FIRST, in its own select. A single select
		// with both the closed eventsClosed channel and a send to a
		// non-full eventChan picks RANDOMLY among the ready cases, so
		// events could keep being enqueued after the app had quit.
		select {
		case <-a.eventsClosed:
			return
		default:
		}
		select {
		case a.eventChan <- EventData{Name: name, Data: data}:
		default:
			fmt.Printf("Dropping frontend event because queue is full: %s\n", name)
		}
	}
}

// GetSavePath returns the current save path. Reads from config or falls back to default.
func (a *App) GetSavePath() string {
	if p := a.savePath(); p != "" {
		return p
	}
	cfg := loadConfig()
	if cfg.SavePath != "" {
		a.setSavePath(cfg.SavePath)
		return cfg.SavePath
	}
	return defaultSavePath()
}

// SetSavePath opens a directory picker, persists the choice, restarts receiver, returns new URL.
func (a *App) SetSavePath() string {
	wailsApp := a.wailsApp()
	if wailsApp == nil {
		return "Error: application not ready"
	}
	selection, err := wailsApp.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "Choose Save Folder for Received Files",
		Directory:            a.GetSavePath(),
		CanChooseDirectories: true,
	}).PromptForSingleSelection()
	if err != nil || selection == "" {
		return "Cancelled"
	}

	// Persist
	cfg := loadConfig()
	cfg.SavePath = selection
	if err := saveConfig(cfg); err != nil {
		fmt.Println("⚠️ Failed to save config:", err)
	}
	a.setSavePath(selection)
	fmt.Printf("📁 Save path changed to: %s\n", selection)

	// Restart receiver on new path
	_ = a.stopReceiver() //nolint:errcheck

	if err := ensureSaveDir(selection); err != nil {
		fmt.Println("⚠️ Failed to create save directory:", err)
		return "Error: Could not create save directory"
	}

	app, port, token, err := beamsync.StartServerE(selection, 3000, a.getTransferSettings(), a.makeCallback())
	if err != nil {
		return a.emitStartError("Receiver failed to start", err)
	}
	a.setReceiverServer(app)

	localIP := getLocalIP()
	a.updateCurrentEndpoint(port, token)
	a.setCurrentIP(localIP)

	url := a.shareURL(port, token)
	fmt.Println("📡 Receiver restarted on new path:", url)
	return url
}

// emitStartError is the failover for server startup failures (bind denied,
// firewall setup failed/cancelled, no free port, TLS error). It pushes a
// user-facing `server_error` event so the UI toasts our message with the
// manual fix steps, and returns an "Error:" string the frontend checks.
func (a *App) emitStartError(context string, err error) string {
	msg := context + ": " + err.Error()
	fmt.Println("❌", msg)
	a.safeEmit("server_error", msg)
	return "Error: " + msg
}

// StartReceiverDefault starts the receiver using the persisted save path (or default).
func (a *App) StartReceiverDefault() string {
	if a.receiverServer() != nil {
		fmt.Println("🔄 Stopping previous receiver server...")
		if err := a.stopReceiver(); err != nil {
			fmt.Println("⚠️ Failed to stop previous server:", err)
		}
	}

	savePath := a.GetSavePath()
	a.setSavePath(savePath)

	if err := ensureSaveDir(savePath); err != nil {
		fmt.Println("⚠️ Failed to create save directory:", err)
		return "Error: Could not create save directory"
	}

	app, port, token, err := beamsync.StartServerE(savePath, 3000, a.getTransferSettings(), a.makeCallback())
	if err != nil {
		return a.emitStartError("Receiver failed to start", err)
	}
	a.setReceiverServer(app)

	localIP := getLocalIP()
	a.updateCurrentEndpoint(port, token)
	a.setCurrentIP(localIP)

	// Embed token in the URL so the mobile page's JS can attach it to requests.
	url := a.shareURL(port, token)
	fmt.Println("📡 Receiver started:", url)
	return url
}

// StartReceiver lets the user pick a save folder.
func (a *App) StartReceiver() string {
	if a.receiverServer() != nil {
		fmt.Println("🔄 Stopping previous receiver server...")
		if err := a.stopReceiver(); err != nil {
			fmt.Println("⚠️ Failed to stop previous server:", err)
		}
	}

	wailsApp := a.wailsApp()
	if wailsApp == nil {
		return "Error: application not ready"
	}
	selection, err := wailsApp.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "Select Folder to Save Received Files",
		CanChooseDirectories: true,
	}).PromptForSingleSelection()
	if err != nil || selection == "" {
		return "Cancelled"
	}
	a.setSavePath(selection)

	app, port, token, err := beamsync.StartServerE(selection, 3000, a.getTransferSettings(), a.makeCallback())
	if err != nil {
		return a.emitStartError("Receiver failed to start", err)
	}
	a.setReceiverServer(app)

	localIP := getLocalIP()
	a.updateCurrentEndpoint(port, token)
	a.setCurrentIP(localIP)

	url := a.shareURL(port, token)
	fmt.Println("📡 Receiver started:", url)
	return url
}

// StartSender lets the user pick files and hosts them for download.
func (a *App) StartSender() string {
	if a.senderServer() != nil {
		fmt.Println("🔄 Stopping previous sender server...")
		if err := a.stopSender(); err != nil {
			fmt.Println("⚠️ Failed to stop previous sender:", err)
		}
	}

	wailsApp := a.wailsApp()
	if wailsApp == nil {
		return "Error: application not ready"
	}
	selection, err := wailsApp.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                   "Select File(s) to Send",
		CanChooseFiles:          true,
		AllowsMultipleSelection: true,
	}).PromptForMultipleSelection()
	if err != nil || len(selection) == 0 {
		return "Cancelled"
	}

	app, port, token, err := beamsync.StartSenderE(selection, a.makeCallback())
	if err != nil {
		return a.emitStartError("Sender failed to start", err)
	}
	a.setSenderServer(app)

	localIP := getLocalIP()
	a.updateCurrentEndpoint(port, token)
	a.setCurrentIP(localIP)

	url := a.shareURL(port, token)

	fmt.Println("========================================")
	fmt.Println("📤 SENDER STARTED:", url)
	fmt.Printf("   token: %s\n", token)
	fmt.Println("========================================")

	go func() {
		time.Sleep(100 * time.Millisecond)
		a.safeEmit("sender_started", url)

		// Emit the selected file list so the desktop UI can show filenames.
		type fileEntry struct {
			Name      string `json:"name"`
			SizeBytes int64  `json:"sizeBytes"`
		}
		entries := make([]fileEntry, 0, len(selection))
		for _, p := range selection {
			entry := fileEntry{Name: filepath.Base(p)}
			if fi, err := os.Stat(p); err == nil {
				entry.SizeBytes = fi.Size()
			}
			entries = append(entries, entry)
		}
		if b, err := json.Marshal(entries); err == nil {
			a.safeEmit("sender_files", string(b))
		}
	}()

	return url
}

// SendFiles starts a sender with the given file paths (used by drag-and-drop).
func (a *App) SendFiles(filePaths []string) string {
	if len(filePaths) == 0 {
		return "Cancelled"
	}

	if a.senderServer() != nil {
		fmt.Println("🔄 Stopping previous sender server...")
		if err := a.stopSender(); err != nil {
			fmt.Println("⚠️ Failed to stop previous sender:", err)
		}
	}

	app, port, token, err := beamsync.StartSenderE(filePaths, a.makeCallback())
	if err != nil {
		return a.emitStartError("Sender failed to start", err)
	}
	a.setSenderServer(app)

	localIP := getLocalIP()
	a.updateCurrentEndpoint(port, token)
	a.setCurrentIP(localIP)

	url := a.shareURL(port, token)

	fmt.Println("========================================")
	fmt.Println("📤 SENDER STARTED (from drag-drop):", url)
	fmt.Printf("   token: %s\n", token)
	fmt.Println("========================================")

	go func() {
		time.Sleep(100 * time.Millisecond)
		a.safeEmit("sender_started", url)

		type fileEntry struct {
			Name      string `json:"name"`
			SizeBytes int64  `json:"sizeBytes"`
		}
		entries := make([]fileEntry, 0, len(filePaths))
		for _, p := range filePaths {
			entry := fileEntry{Name: filepath.Base(p)}
			if fi, err := os.Stat(p); err == nil {
				entry.SizeBytes = fi.Size()
			}
			entries = append(entries, entry)
		}
		if b, err := json.Marshal(entries); err == nil {
			a.safeEmit("sender_files", string(b))
		}
	}()

	return url
}

// StopReceiver stops the receiver server.
func (a *App) StopReceiver() string {
	if a.receiverServer() != nil {
		fmt.Println("🛑 Stopping receiver server...")
		if err := a.stopReceiver(); err != nil {
			return "Error stopping server"
		}
		return "Receiver stopped"
	}
	return "No receiver running"
}

// StopSender stops the sender server.
func (a *App) StopSender() string {
	if a.senderServer() != nil {
		fmt.Println("🛑 Stopping sender server...")
		if err := a.stopSender(); err != nil {
			return "Error stopping sender"
		}
		return "Sender stopped"
	}
	return "No sender running"
}

// ResetApp stops all servers and resets state.
func (a *App) ResetApp() {
	fmt.Println("🔄 Resetting App State...")
	a.StopReceiver()
	a.StopSender()
	a.setReceiverServer(nil)
	a.setSenderServer(nil)
	a.clearEndpoint()
}

// OpenFile opens a received file with the system default application.
func (a *App) OpenFile(filename string) string {
	savePath := a.savePath()
	if savePath == "" {
		return "Error: No active save directory"
	}

	fullPath := filepath.Join(savePath, filepath.Base(filename))
	fmt.Println("📂 Opening file:", fullPath)

	var commandName string
	var args []string
	switch stdruntime.GOOS {
	case "windows":
		// rundll32 avoids cmd.exe parsing pitfalls of `cmd /c start`
		// (spaces, &, ^, trailing backslashes in paths).
		commandName = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", fullPath}
	case "darwin":
		commandName = "open"
		args = []string{fullPath}
	default:
		commandName = "xdg-open"
		args = []string{fullPath}
	}

	if err := exec.Command(commandName, args...).Start(); err != nil {
		return fmt.Sprintf("Error opening file: %v", err)
	}
	return "File opened"
}

// GetReceivedFiles returns existing files in the save directory so the UI
// can restore the received-files log after a restart or reconnect.
func (a *App) GetReceivedFiles() []ReceivedFile {
	savePath := a.savePath()
	if savePath == "" {
		return nil
	}
	entries, err := os.ReadDir(savePath)
	if err != nil {
		fmt.Println("GetReceivedFiles: could not read dir:", err)
		return nil
	}

	type receivedFileWithModTime struct {
		file    ReceivedFile
		modTime time.Time
	}

	var files []receivedFileWithModTime
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, receivedFileWithModTime{
			file: ReceivedFile{
				Name:      e.Name(),
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().Format("02 Jan - 15:04"),
			},
			modTime: info.ModTime(),
		})
	}
	// Sort newest-first by the mod time already loaded from the directory scan.
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.After(files[j].modTime)
	})

	result := make([]ReceivedFile, 0, len(files))
	for _, file := range files {
		result = append(result, file.file)
	}
	return result
}

// ---------------------------------------------------------
// TRANSFER PERMISSION METHODS
// ---------------------------------------------------------

// getTransferSettings loads settings from config, falling back to defaults.
func (a *App) getTransferSettings() beamsync.TransferSettings {
	cfg := loadConfig()
	if cfg.TransferSettings.Mode == "" {
		return beamsync.DefaultTransferSettings()
	}
	return cfg.TransferSettings
}

// GetTransferSettings returns the current transfer permission settings to the frontend.
func (a *App) GetTransferSettings() beamsync.TransferSettings {
	return a.getTransferSettings()
}

// SaveTransferSettings persists the given settings and live-updates the running server.
func (a *App) SaveTransferSettings(settings beamsync.TransferSettings) string {
	cfg := loadConfig()
	cfg.TransferSettings = settings
	if err := saveConfig(cfg); err != nil {
		return fmt.Sprintf("Error saving settings: %v", err)
	}
	// Update the running server's settings in-place (no restart needed)
	if srv := a.receiverServer(); srv != nil {
		// UpdateSettings swaps the whole struct atomically. Writing through
		// Settings() would mutate the live blocklist/trustlist while HTTP
		// handlers read it.
		srv.UpdateSettings(settings)
	}
	fmt.Println("✅ Transfer settings saved:", settings.Mode)
	return "ok"
}

// ApproveTransfer is retained for API compatibility with the frontend.
//
// Ask First no longer blocks a transfer on a user click — the receiver
// approves immediately and logs the request — so there is nothing left to
// approve. The call is a safe no-op that drops any stale pending transfer
// for the given id. The frontend no longer invokes it.
func (a *App) ApproveTransfer(id string) {
	if srv := a.receiverServer(); srv != nil {
		srv.RespondToTransfer(id, true)
	}
}

// RejectTransfer is retained for API compatibility with the frontend.
//
// Ask First no longer blocks a transfer on a user click, so there is nothing
// left to reject. The call is a safe no-op that drops any stale pending
// transfer for the given id. The frontend no longer invokes it.
func (a *App) RejectTransfer(id string) {
	if srv := a.receiverServer(); srv != nil {
		srv.RespondToTransfer(id, false)
	}
}

// ---------------------------------------------------------
// UPDATE CHECKER
// ---------------------------------------------------------

// CheckForUpdate calls the GitHub Releases API and returns update info.
// The User-Agent header encodes the current version + OS, giving GitHub's
// traffic analytics natural DAU and platform signals at zero privacy cost.
func (a *App) CheckForUpdate() UpdateInfo {
	info := UpdateInfo{CurrentVersion: a.versionString()}

	userAgent := fmt.Sprintf(
		"BeamSync/%s (%s; %s)",
		a.versionString(), stdruntime.GOOS, stdruntime.GOARCH,
	)

	req, err := http.NewRequest("GET",
		"https://api.github.com/repos/PranavAgarkar07/BeamSync/releases/latest", nil)
	if err != nil {
		fmt.Println("⚠️ UpdateCheck: could not build request:", err)
		return info
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.github+json")

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("⚠️ UpdateCheck: request failed (offline?):", err)
		return info
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Println("⚠️ UpdateCheck: could not read response:", err)
		return info
	}

	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		fmt.Println("⚠️ UpdateCheck: could not parse response:", err)
		return info
	}

	info.LatestVersion = release.TagName
	info.ReleaseURL = release.HTMLURL
	// Trim release notes to avoid overwhelming the UI
	notes := strings.TrimSpace(release.Body)
	if len(notes) > 280 {
		notes = notes[:280] + "…"
	}
	info.ReleaseNotes = notes
	info.UpdateAvailable = isNewerVersion(a.versionString(), release.TagName)

	fmt.Printf("🔍 UpdateCheck: current=%s latest=%s available=%v\n",
		a.versionString(), release.TagName, info.UpdateAvailable)
	return info
}

// checkForUpdateAndNotify runs in a goroutine on startup. Emits an event
// to the frontend only when a new release is available.
func (a *App) checkForUpdateAndNotify() {
	// Small delay so the UI finishes loading before we show the banner
	time.Sleep(3 * time.Second)
	info := a.CheckForUpdate()
	if info.UpdateAvailable {
		if data, err := json.Marshal(info); err == nil {
			a.safeEmit("update_available", string(data))
		}
	}
}

// ---------------------------------------------------------
// HELPERS
// ---------------------------------------------------------

func getLocalIP() string {
	ip := beamsync.GetLocalIP()
	if ip == "127.0.0.1" {
		fmt.Println("⚠️ Could not detect LAN IP (offline with no route?), falling back to 127.0.0.1")
	}
	return ip
}

// resolveLocalIP returns the host's current LAN IP.
//
// It is a seam so the IP-change handling in processEvents and startIPMonitor
// can be exercised in tests: a test can point ipResolver at a fixed address
// instead of depending on the machine's real network.
func (a *App) resolveLocalIP() string {
	if a.ipResolver != nil {
		return a.ipResolver()
	}
	return getLocalIP()
}

// pollIPChange checks the LAN address once and publishes a refreshed URL if
// it changed. It returns the published URL, or "" when nothing changed.
//
// It is the single implementation behind both IP-change detectors (the
// 3-second monitor and the device_connected event), so the two paths cannot
// drift apart, and it is a seam a test can drive directly.
func (a *App) pollIPChange() string {
	newURL := a.handleIPChange(a.resolveLocalIP())
	if newURL == "" {
		return ""
	}
	fmt.Println("📡 Updating URL to:", newURL)
	a.emitURLChanged(newURL)
	return newURL
}

// startIPMonitor polls for IP changes every 3 seconds.
func (a *App) startIPMonitor() {
	interval := a.ipPollInterval
	if interval <= 0 {
		interval = 3 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// The context is absent only in tests (the Wails runtime supplies it
		// in production). Guard it like safeEmit does so the monitor can run
		// without a live runtime.
		var done <-chan struct{}
		if ctx := a.wailsContext(); ctx != nil {
			done = ctx.Done()
		}
		select {
		case <-done:
			return
		case <-a.ipMonitorStop:
			return
		case <-ticker.C:
			a.pollIPChange()
		}
	}
}
