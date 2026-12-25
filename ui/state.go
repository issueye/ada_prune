package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/issueye/ada_prune/internal/admin"
	"github.com/issueye/ada_prune/internal/app"
	"github.com/issueye/ada_prune/internal/gateway"
	"github.com/issueye/ada_prune/internal/provider"
	"github.com/issueye/ada_prune/internal/store"
	chatui "github.com/oneo-me/onevra/source/components/chat"
)

// uiState is the window's state. The view reads it on the main thread only;
// background work posts changes through Window.Update.
type uiState struct {
	app *app.App
	win *mygo.Window

	page    string
	loading bool
	// pageLoaded reports whether the current page's data has arrived at
	// least once since the user navigated to it. Until it has, the body
	// shows a loading (or load-error) panel instead of the page itself, so
	// an unloaded page never reads as an empty one. A failed poll after a
	// successful load keeps it true: stale data plus the error line beats
	// blanking the page.
	pageLoaded bool
	// onboardingDismissed hides the dashboard's setup-progress card for the
	// rest of the session; it returns on the next launch until all three
	// steps are done.
	onboardingDismissed bool
	// toastSeq numbers the toasts flash queues; toastQueue holds the ones the
	// view has not handed to the window's toast stack yet, and lastToast keeps
	// the newest for the view tests.
	toastSeq   uint64
	toastQueue []gui.Toast
	lastToast  gui.Toast

	overview admin.Overview
	status2  admin.Status
	pageErr  string
	// failed7d is the dashboard's 7-day failed-request count, the base of the
	// availability line under the health card.
	failed7d int64

	providers   []admin.ProviderView
	models      []admin.ModelView
	routeModels []store.RouteModel
	credentials []store.Credential
	clientKeys  []store.ClientKey
	endpoints   []store.Endpoint
	logs        store.LogsPage
	usage       store.UsagePage
	usageDaily  store.UsagePage
	// usageByModel / usageByProvider feed the statistics page's share
	// charts, whatever dimension the detail table groups by.
	usageByModel    store.UsagePage
	usageByProvider store.UsagePage
	// usageTrendMetric picks the trend chart's measure: token (default),
	// requests or cost. Switching re-renders from usageDaily, no refetch.
	usageTrendMetric string
	settings         admin.SettingsView
	adapters         []provider.Descriptor

	// Selection per table, -1 for none.
	providerSel int
	credSel     int
	keySel      int
	logSel      int
	recentSel   int

	// Table state (scroll, column widths, chosen row).
	logTable      gui.ListState
	recentTable   gui.ListState
	usageTable    gui.ListState
	providerTable gui.ListState
	credTable     gui.ListState
	keyTable      gui.ListState
	endpointTable gui.ListState

	// Filters.
	logEndpoint string
	logStatus   string
	usageGroup  string
	usageRange  string
	modelQuery  string
	// The model page's facet filters: one capability chip and one provider.
	modelCapFilter      string
	modelProviderFilter int64

	// Forms.
	createdToken string
	// pendingKeyCopyID is the client key whose plaintext copy the user just
	// confirmed; view performs the reveal with that frame's context (the
	// clipboard write needs a live one) and clears it.
	pendingKeyCopyID int64
	// The client-key create dialog: name and optional quota (token count).
	keyFormOpen  bool
	keyFormName  string
	keyFormQuota string
	keyFormError string
	// settingsError is the save-time error of the settings page; field-level
	// problems live in settingsFieldError instead.
	settingsError string
	// settingsBase snapshots the loaded field texts, so the dirty pill counts
	// the fields the user actually changed.
	settingsBase map[string]string

	// Destructive-action confirmation. confirmAction runs only when the
	// dialog's confirm button is chosen; Escape or Cancel drops it.
	confirmOpen    bool
	confirmTitle   string
	confirmMessage string
	confirmLabel   string
	confirmAction  func()

	// Command palette (Cmd+K): one search box over pages and global actions.
	paletteOpen  bool
	paletteQuery string

	// Request log paging and the live tail the background poll honors. The
	// tail only follows page 1: an older page must not shift under the reader
	// as new requests land.
	logPage     int
	logPageSize int
	liveTail    bool

	// The whole model catalogue, for the search box's local filtering.
	modelsAll []admin.ModelView

	// Monotonic counter of background loads; only the newest one may apply,
	// so a slow fetch of a page the user already left cannot win.
	loadSeq uint64

	// The address the gateway actually bound at startup. The configured port
	// can drift: the desktop shell scans forward when the default is taken.
	boundHost string
	boundPort int

	// sidebarCollapsed folds the navigation to an icon rail. The choice
	// persists across restarts in the settings store.
	sidebarCollapsed bool

	// dark selects the night palette ("值班模式"). It is a rendering choice,
	// persisted next to the sidebar preference.
	dark bool

	// mini is the desktop mini window's state (P26, ui/mini.go).
	mini miniState
	// onMiniEnabledChanged refreshes surfaces outside the main view that
	// name the mini window's state — the tray menu label. Run wires it.
	onMiniEnabledChanged func()

	// Provider form. formOpen shows the panel; formIsNew decides whether saving
	// creates or updates.
	formOpen           bool
	formIsNew          bool
	formProviderID     int64
	formKind           string
	formAccessMode     gateway.AccessMode
	formProtocol       string
	formName           string
	formBaseURL        string
	formProxy          string
	formSecret         string
	formHeaders        string
	formEnabled        bool
	formAllowPrivate   bool
	formError          string
	formCredentialID   int64
	formCredentialMask string
	// The secret-bearing fields render masked until the user explicitly
	// reveals them; every open of the form resets all three.
	formShowSecret  bool
	formShowProxy   bool
	formShowHeaders bool

	// Model form: add one model by hand, or edit an existing one. The dialog
	// previews the public id — {provider}/{upstream} — the client sends in the
	// model field; editing keeps that id stable.
	modelFormOpen        bool
	modelFormIsNew       bool
	modelFormID          int64
	modelFormProviderID  int64
	modelFormUpstream    string
	modelFormDisplay     string
	modelFormPublicID    string
	modelFormProtocol    string
	modelFormContext     string
	modelFormMaxTokens   string
	modelFormInputPrice  string
	modelFormCachePrice  string
	modelFormOutputPrice string
	modelFormVision      bool
	modelFormTools       bool
	modelFormEnabled     bool
	modelFormError       string
	modelFormSaving      bool

	// Route model form: a public name plus the models it aggregates. Members
	// may come from different providers; the chain order decides the priority
	// (the top member is tried first), so the form keeps an explicit order
	// instead of per-member number fields.
	routeFormOpen     bool
	routeFormIsNew    bool
	routeFormID       int64
	routeFormName     string
	routeFormStrategy string
	routeFormRemark   string
	routeFormEnabled  bool
	routeFormMembers  map[int64]*routeMemberDraft
	routeFormOrder    []int64
	routeFormError    string
	routeFormSaving   bool

	// Chat test page: the picked provider/model, the turns, and the one live
	// call. chatSend is a function so the view test can script a turn without a
	// network; newUIState wires it to app.TestChat.
	chatProviderID int64
	chatModel      string
	chatQuery      string
	chatDraft      string
	chatMessages   []chatMessage
	chatSending    bool
	chatStreamOn   bool
	// chatPickerWidth is the split's first pane width; chatPickerHidden folds
	// that pane away entirely when the transcript needs the room, and
	// chatPickerPinned records an explicit fold/unfold that wins over the
	// automatic narrow-window fold. All three are session choices, not
	// persisted preferences.
	chatPickerWidth  float32
	chatPickerHidden bool
	chatPickerPinned bool
	// chatMD is the Markdown options every answer shares. The zero value
	// follows the window theme, so answers read correctly in night mode.
	chatMD markdown.Options
	// chatTemperature and chatMaxTokens are the two sampling chips above the
	// composer. Zero max tokens means "let the model decide", so the field is
	// left out of the request entirely.
	chatTemperature float64
	chatMaxTokens   int
	chatCollapsed   map[int64]bool
	chatCancel      func()
	chatSeq         int64
	chatList        gui.ListState
	chatSend        chatSender
	// chatQueuedPrompt is the draft a Running composer accepted to interrupt
	// the live turn: once that turn finishes, the queued prompt starts.
	chatQueuedPrompt string
	// chatMeter retains the context ring's popover state.
	chatMeter chatui.MeterState

	// Model discovery dialog: pick a provider, list its upstream catalogue,
	// choose what to import.
	discoverOpen       bool
	discoverProviderID int64
	discoverLoading    bool
	discoverImporting  bool
	discoverError      string
	discoverSummary    string
	discoverRows       []admin.DiscoveredModelView
	discoverChecked    map[string]bool

	portText       string
	hostText       string
	levelText      string
	retentionText  string
	maxInflightTxt string
	defaultModel   string
	// Watchdog timeouts in seconds; the config stores milliseconds.
	streamIdleText    string
	nonStreamIdleText string
	// The rest of the editable settings, all text fields so invalid input is
	// reported before it reaches the service. Seconds fields divide the
	// config's milliseconds; allowAnonymous is the one checkbox.
	keepAliveText    string
	maxBodyText      string
	allowAnonymous   bool
	logFileText      string
	modelRefreshText string
	usageRefreshText string
	driftCheckText   string
	idleSweepText    string
	// settingsSection is the left-hand category the settings page shows.
	settingsSection string
	// Routing form state (the 路由 settings section).
	sessionAffinity bool
	sessionTTLText  string
	// Privacy redaction form state (the 隐私脱敏 settings section).
	privacyEnabled bool
	privacyAction  string
	privacyRestore bool
	privacyKinds   map[string]bool
	// Dry-run preview state; never persisted.
	privacyDryRunText    string
	privacyDryRunHits    string
	privacyDryRunPreview string
	// Salt-reset inline confirmation (no popup): armed shows the
	// confirm row; the note reports the outcome.
	privacySaltResetArmed bool
	privacySaltResetNote  string
	// Master-key rotation + client-key reveal switch (settings 数据区).
	masterKeyRotateArmed bool
	masterKeyRotateNote  string
	clientKeyReveal      bool
	clientKeyRevealKnown bool
	clientKeyRevealArmed bool
	clientKeyRevealNote  string
}

// routeMemberDraft is one model row of the route form. The chain order
// (routeFormOrder) decides the priority; WeightText edits the member
// weight the weighted strategy reads.
type routeMemberDraft struct {
	Selected   bool
	Weight     int
	WeightText string
	Enabled    bool
}

// logPageSizeOptions are the page sizes the log pager offers, smallest first.
var logPageSizeOptions = []string{"20", "50", "100", "200"}

func newUIState(a *app.App) *uiState {
	s := &uiState{
		app:              a,
		page:             "/",
		logEndpoint:      "全部",
		logStatus:        "全部",
		logPage:          1,
		logPageSize:      20,
		liveTail:         true,
		usageGroup:       "day",
		usageRange:       "30d",
		usageTrendMetric: "token",
		providerSel:      -1,
		credSel:          -1,
		keySel:           -1,
		logSel:           -1,
		recentSel:        -1,
		chatStreamOn:     true,
		chatTemperature:  0.7,
		chatPickerWidth:  276,
		chatSend:         a.TestChat,
	}
	// The collapsed sidebar survives restarts; a missing or unreadable
	// setting just means the default (expanded).
	if v, err := a.Store.GetSetting(settingSidebarCollapsed); err == nil && v == "1" {
		s.sidebarCollapsed = true
	}
	if v, err := a.Store.GetSetting(settingTheme); err == nil && v == "dark" {
		s.dark = true
	}
	s.mini.prefs = parseMiniPrefs(a.Store.GetSetting)
	return s
}

// settingTheme stores the light/dark choice between runs.
const settingTheme = "gui.theme"

// toggleTheme flips between the paper and night palettes and remembers it.
func (s *uiState) toggleTheme() {
	s.dark = !s.dark
	value := "light"
	if s.dark {
		value = "dark"
	}
	if err := s.app.Store.SetSetting(settingTheme, value); err != nil {
		s.flash("无法保存界面偏好: "+err.Error(), true)
	}
	if s.win != nil {
		s.win.Update(func() {})
	}
}

// settingSidebarCollapsed stores the sidebar's folded state between runs.
const settingSidebarCollapsed = "gui.sidebarCollapsed"

// toggleSidebar folds or unfolds the navigation rail and remembers the choice.
func (s *uiState) toggleSidebar() {
	s.sidebarCollapsed = !s.sidebarCollapsed
	value := "0"
	if s.sidebarCollapsed {
		value = "1"
	}
	if err := s.app.Store.SetSetting(settingSidebarCollapsed, value); err != nil {
		s.flash("无法保存界面偏好: "+err.Error(), true)
	}
}

// pageTitles is the header of each page.
type pageTitle struct{ Kicker, Title, Subtitle string }

var pageTitles = map[string]pageTitle{
	"/":             {"监控 · 总览", "总览", "流量、费用与供应商健康度"},
	"/logs":         {"监控 · 请求日志", "请求日志", "最近的网关调用"},
	"/usage":        {"监控 · 用量统计", "用量统计", "按天 / 每日模型 / 模型 / 供应商 / 密钥的消耗"},
	"/providers":    {"网关 · 上游", "供应商", "上游服务、探活与适配器配置"},
	"/models":       {"网关 · 模型目录", "模型", "对外模型、上游映射与可路由性"},
	"/route-models": {"网关 · 路由模型", "路由模型", "把多家供应商的模型聚合成一个对外 ID"},
	"/chat":         {"网关 · 对话测试", "对话测试", "选供应商与模型，直接和上游走一轮"},
	"/credentials":  {"网关 · 上游凭据", "凭据", "上游密钥池与额度状态"},
	"/keys":         {"网关 · 访问", "客户端密钥", "下游工具使用的 sk-prune-* 密钥"},
	"/endpoints":    {"系统 · 端点", "端点", "数据面入口"},
	"/settings":     {"系统 · 设置", "设置", "服务与协议参数"},
	"/about":        {"系统 · 关于", "关于", "版本、数据目录与运行状态"},
}

// navItem is one sidebar entry. Icon is the stroke glyph beside the label;
// it is a lazy parse so the SVGs build on first draw, not at init.
type navItem struct {
	Path  string
	Label string
	Icon  func() *gui.SVG
}

// navGroups is the sidebar structure.
var navGroups = []struct {
	Title string
	Items []navItem
}{
	{"监控", []navItem{
		{"/", "总览", iconDashboard},
		{"/logs", "请求日志", iconLogs},
		{"/usage", "用量统计", iconUsage},
	}},
	{"网关", []navItem{
		{"/providers", "供应商", iconProviders},
		{"/models", "模型", iconModels},
		{"/route-models", "路由模型", iconRoutes},
		{"/credentials", "凭据", iconCredentials},
		{"/keys", "客户端密钥", iconKeys},
		{"/chat", "对话测试", iconChat},
	}},
	{"系统", []navItem{
		{"/endpoints", "端点", iconEndpoints},
		{"/settings", "设置", iconSettings},
		{"/about", "关于", iconAbout},
	}},
}

// fetched is one page's data, assembled off the main thread.
type fetched struct {
	overview *admin.Overview
	status   *admin.Status
	lists    *lists
	settings *admin.SettingsView
	adapters []provider.Descriptor
	// logPageFix carries a corrected log page when the fetched offset fell
	// past the end of the log (rows deleted under the reader).
	logPageFix int
}

type lists struct {
	providers       []admin.ProviderView
	models          []admin.ModelView
	routeModels     []store.RouteModel
	credentials     []store.Credential
	clientKeys      []store.ClientKey
	endpoints       []store.Endpoint
	logs            store.LogsPage
	usage           store.UsagePage
	usageDaily      store.UsagePage
	usageByModel    store.UsagePage
	usageByProvider store.UsagePage
	// failed7d counts the window's 4xx+5xx rows for the dashboard's
	// availability line; usage_daily does not track errors.
	failed7d int64
}

// reload fetches the current page with the header spinner.

// reloadQuiet refreshes without touching the spinner: a poll that blinks reads as
// flicker rather than progress.
// reloadQuiet refreshes without touching the spinner: a poll that blinks reads as
// flicker rather than progress.

// refresh loads synchronously. The view test calls it without a window.

// onPageChange loads the page the user just chose.
func (s *uiState) onPageChange() {
	// The log tail restarts at its newest page on every fresh visit, and both
	// detail drawers close with the page they belonged to.
	s.logPage = 1
	s.logSel = -1
	s.providerSel = -1
	// The new page has no data yet: the body shows its loading panel until
	// the fetch lands, and the previous page's error does not follow.
	s.pageLoaded = false
	s.pageErr = ""
	if s.page != "/keys" {
		// The created-key banner never outlives its page: leaving /keys wipes
		// it, so a secret cannot sit unnoticed in a panel the user forgot.
		s.createdToken = ""
	}
	s.usage = store.UsagePage{}
	s.usageDaily = store.UsagePage{}
	s.usageByModel = store.UsagePage{}
	s.usageByProvider = store.UsagePage{}
	s.logs = store.LogsPage{}
	s.reload()
}

// navigate switches pages programmatically — shortcuts, the palette, in-page
// links — and loads the target, the same path a sidebar click takes.
func (s *uiState) navigate(path string) {
	if path == s.page {
		return
	}
	s.page = path
	s.onPageChange()
}

// navItems flattens the sidebar groups in display order; the number shortcuts
// and the palette both address pages by this order.
func navItems() []navItem {
	var out []navItem
	for _, group := range navGroups {
		out = append(out, group.Items...)
	}
	return out
}

// dialogOpen reports whether a modal (a form, the confirmation, or a detail
// drawer) covers the window: window shortcuts must not act on the page
// underneath it.
func (s *uiState) dialogOpen() bool {
	return s.formOpen || s.modelFormOpen || s.discoverOpen || s.routeFormOpen ||
		s.paletteOpen || s.confirmOpen || s.keyFormOpen ||
		s.logDetailOpen() || s.providerDetailOpen()
}

// confirm asks before a destructive action runs. The label names the confirm
// button (删除, 轮换, …); Escape or Cancel drops the action.
func (s *uiState) confirm(title, message, label string, action func()) {
	s.confirmOpen = true
	s.confirmTitle = title
	s.confirmMessage = message
	s.confirmLabel = label
	s.confirmAction = action
}

// flash reports an action's outcome as a toast, tiered the way the design
// spec asks: a success shows for three seconds and goes away by itself, a
// failure stays until its close button — an upstream failure must not be able
// to flash by unnoticed. The toast stack itself is the window's overlay, so
// nothing on the page has to reserve room for feedback.
func (s *uiState) flash(message string, isErr bool) {
	s.toastSeq++
	toast := gui.Toast{
		ID:    fmt.Sprintf("toast-%d", s.toastSeq),
		Title: message,
		Type:  "success",
	}
	if isErr {
		toast.Type = "error"
		// Until closed: the failure never clears itself.
		toast.Timeout = -1
	} else {
		toast.Timeout = 3 * time.Second
	}
	s.toastQueue = append(s.toastQueue, toast)
	s.lastToast = toast
}

// ---- actions ----
//
// Each action runs off the main thread and re-applies its result on the main
// thread. They all report through flash so a failure is never silent.

func (s *uiState) run(label string, fn func() error) {
	go func() {
		err := fn()
		if s.win == nil {
			return
		}
		s.win.Update(func() {
			if err != nil {
				s.flash(label+"失败: "+err.Error(), true)
				return
			}
			s.flash(label+"成功", false)
			s.reloadQuiet()
		})
	}()
}

// ---- model form ----

// openModelForm resets and opens the manual add dialog, preselecting the
// provider the dialog used last (or the first one).

// openEditModel fills the dialog from the chosen card. The public id is
// preserved on save, so clients holding that id keep routing to the model.

// modelFormProvider returns the provider chosen in the dialog.

// modelFormProviderName names the provider chosen in the dialog.

// modelFormPublicName is the id the dialog previews: the provider-namespaced
// upstream name, exactly what a client sends back in the model field. Editing
// keeps the stored id instead of recomputing it.

// saveModelForm creates a new model or updates the edited one.

// ---- route model form ----

// openRouteForm starts a new route model. Every model starts unselected so the
// operator sees the whole catalogue and picks deliberately.

// openEditRoute fills the form from an existing route, preserving member order
// priority, weight and each member's enabled flag.

// routeMemberCount counts the selected members of the open form.

// saveRouteForm validates the draft and creates or updates the route model.

// routeInput rebuilds an update payload from a stored route, changing only the
// enabled flag. Member enabled states and weights are preserved.

// routeRoutable reports whether any enabled member can serve right now: the
// model is enabled, its provider is enabled and it has an active credential.

// parseOptionalInt reads a blank-or-number field; empty means zero.

// parseOptionalPrice reads a blank-or-number price; empty means zero.

// numberText renders a number for an editable text field: zero is blank.

// ---- model discovery ----

// discoverProviderName names the dialog's selected provider, for the public-id
// preview of each catalogue row.

// discoverableProviders lists providers whose adapter can enumerate models.

// openDiscover resets the dialog and picks the first provider that can list
// models.

// fetchDiscovered asks the chosen provider's adapter for its upstream catalogue.

// importProtocol is the upstream protocol imported models inherit: the
// provider's configured one, or empty so the service falls back to the
// adapter's native protocol.

// importDiscovered creates the checked models under the chosen provider.

// copyClientKey decrypts the stored plaintext onto the clipboard. It runs on
// the main thread on purpose: the reveal is one indexed read plus a decrypt,
// and the clipboard write needs the render context.

// ---- provider form ----

// Protocols a provider can speak. The form offers these instead of adapter kinds:
// an operator thinks in protocols, and the kind is an implementation detail the
// gateway picks.
// Protocols a provider can speak. The form offers these instead of adapter kinds:
// an operator thinks in protocols, and the kind is an implementation detail the
// gateway picks.
// Protocols a provider can speak. The form offers these instead of adapter kinds:
// an operator thinks in protocols, and the kind is an implementation detail the
// gateway picks.
// Protocols a provider can speak. The form offers these instead of adapter kinds:
// an operator thinks in protocols, and the kind is an implementation detail the
// gateway picks.
const (
	protocolAnthropic       = "anthropic"
	protocolOpenAIChat      = "openai_chat"
	protocolOpenAIResponses = "openai_responses"
)

// providerProtocols is the form's option list, in display order.
var providerProtocols = []string{protocolAnthropic, protocolOpenAIChat, protocolOpenAIResponses}

// protocolLabel names a protocol for the operator.
func protocolLabel(protocol string) string {
	switch protocol {
	case protocolAnthropic:
		return "Anthropic Messages"
	case protocolOpenAIChat:
		return "OpenAI Chat"
	case protocolOpenAIResponses:
		return "OpenAI Responses"
	default:
		return protocol
	}
}

// protocolForLabel reverses protocolLabel, for the select's display values.

// protocolLabels returns the display names for the form's select.

// kindForProtocol maps a protocol onto the adapter that speaks it.

// protocolOf reads the protocol a provider speaks.
//
// Anthropic has its own adapter; the OpenAI family shares one adapter and records
// the configured protocol in adapter_config.

// providerProtocolLabel is the protocol column's text: the protocol's display
// name for the three form protocols, the registry label for vendor adapters.

// editableProtocol reports whether the form may change this provider's protocol.

// accessModeLabel names an access mode for the operator.

// reverseProxyAdapters lists the registered adapters classified as reverse
// proxies, for the form's type-grouped choice.

// setFormAccessMode switches the form's type group. Reverse proxies pick their
// adapter directly (the first registered one by default); API providers derive
// the kind from the protocol at save time.

// openNewProvider resets the form for a new provider.

// openEditProvider fills the form from a provider and its primary credential.
// The form remembers the provider by id, and the table selection follows it:
// a row action can be used without clicking the row first, and the rest of the
// dialog must still describe the row whose menu was opened.

// saveProviderForm validates the form and writes the provider and its key.

// formProviderView returns the provider the open form edits, if any. The form
// holds an id rather than the table index, so a background refresh that
// reorders the list cannot make it edit the wrong row.

// renderHeaders turns a header map into the form's "Key: Value" lines.

// parseHeaders reads "Key: Value" lines into a map.

// secretboxLooksMasked reports whether a value is a mask rather than a new key.

// sortStrings sorts in place without pulling sort into the view code.

// router is exposed for the about page.
func (s *uiState) router() *gateway.Router { return s.app.Router }
