// Package ui is AdaPrune's native management window. It draws with mygo's UI
// toolkit: no webview, no front-end build, one binary.
//
// The package is split by function so a change lands in one small unit:
//
//	run.go        process shell: single instance, listener, window, tray
//	chrome.go     window frame: title bar, rail column, page header, status strip
//	sidebar.go    navigation rail, its brand and its toggle
//	theme.go      "白纸 · 发丝线" light and dark tokens
//	icons.go      24px stroke SVG set
//	components.go shared surfaces: panels, rows, pills, instruments, empty states
//	drawer.go     shared right-edge detail drawer for requests and providers
//	format.go     number, money, duration and mask formatting
//	forms.go      field helpers shared by settings and provider forms
//	dashboard.go  overview: instrument band, 24h traffic, provider health
//	logs.go       request log: filters, table, pager, detail drawer content
//	usage.go      usage: token summaries and trend
//	providers.go  provider list and detail drawer content
//	provider_form.go provider create/edit dialog
//	models.go     model catalogue cards, forms and discovery
//	routes.go     route-model list and members
//	credentials.go upstream credential table
//	keys.go       client-key table and one-time plaintext
//	chat.go       conversation test bench: picker, transcript, composer
//	endpoints.go  built-in and custom endpoints
//	settings.go   settings categories and sections
//	about.go      version, storage, adapters
//	palette.go    command palette (Ctrl+K)
//
// State lives in state.go (frame state and loading) plus state_*.go for the
// operations of one feature, mirroring the page files.
package ui
