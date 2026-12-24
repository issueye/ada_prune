package ui

import (
	"context"
	"strconv"
	"time"

	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
)

// reload fetches the current page with the header spinner.
func (s *uiState) reload() { s.load(true) }

// reloadQuiet refreshes without touching the spinner: a poll that blinks reads as
// flicker rather than progress.
// reloadQuiet refreshes without touching the spinner: a poll that blinks reads as
// flicker rather than progress.
func (s *uiState) reloadQuiet() { s.load(false) }

func (s *uiState) load(showSpinner bool) {
	if s.win == nil {
		return
	}
	if showSpinner {
		s.loading = true
	}
	// Only the newest load may apply. A filter change must never be swallowed
	// because an older load is still in flight, and a slow answer for a page
	// or filter the user already left must not overwrite fresher data.
	s.loadSeq++
	seq := s.loadSeq
	page := s.page
	go func() {
		f, err := s.fetch(page)
		// Every mutation of the state happens on the main thread.
		s.win.Update(func() {
			if seq != s.loadSeq {
				return
			}
			if showSpinner {
				s.loading = false
			}
			if err != nil {
				// The page's own errorLine carries the detail; a poll failing
				// every five seconds must not stack persistent notices.
				s.pageErr = err.Error()
				return
			}
			s.pageErr = ""
			s.apply(page, f)
		})
	}()
}

// refresh loads synchronously. The view test calls it without a window.
func (s *uiState) refresh() error {
	f, err := s.fetch(s.page)
	if err != nil {
		s.pageErr = err.Error()
		return err
	}
	s.pageErr = ""
	s.apply(s.page, f)
	return nil
}

func (s *uiState) fetch(page string) (fetched, error) {
	var f fetched
	ctx := context.Background()

	ov, err := s.app.Admin.Overview(ctx)
	if err != nil {
		return f, err
	}
	f.overview = &ov

	st, err := s.app.Admin.Status(ctx)
	if err == nil {
		f.status = &st
	}
	// The adapter catalogue drives the provider form's kind list, so every page
	// that can open the form needs it. It lands with the fetched payload and is
	// applied on the main thread, like every other state write.
	if descriptors, adapterErr := s.app.Admin.Adapters(ctx); adapterErr == nil {
		f.adapters = descriptors
	}

	switch page {
	case "/":
		// The dashboard shows provider health, the last requests and the
		// compare windows: yesterday for the KPI deltas, a week for the
		// availability line. All of it rides the same payload. The endpoints
		// list feeds the first-run card's protocol paths.
		rows, err := s.app.Admin.ListProviders(ctx)
		if err != nil {
			return f, err
		}
		logs, err := s.app.Admin.Logs(ctx, admin.LogsQuery{Limit: 5})
		if err != nil {
			return f, err
		}
		endpoints, err := s.app.Admin.ListEndpoints(ctx)
		if err != nil {
			return f, err
		}
		from := time.Now().AddDate(0, 0, -7).Format("2006-01-02")
		daily, err := s.app.Admin.Usage(ctx, admin.UsageQuery{From: from, GroupBy: store.GroupByDay})
		if err != nil {
			return f, err
		}
		// The recent table reads model display names, so the dashboard carries
		// the same catalogue the models page uses.
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		// The setup guide's third step is a client key, so the dashboard
		// carries the pool to know whether onboarding is actually done.
		keys, err := s.app.Admin.ListClientKeys(ctx)
		if err != nil {
			return f, err
		}
		// The availability line counts the window's failed calls; two cheap
		// totals beat pulling the rows themselves.
		weekStart := time.Now().AddDate(0, 0, -7).UnixMilli()
		bad4, err := s.app.Admin.Logs(ctx, admin.LogsQuery{Limit: 1, From: weekStart, Status: "4xx"})
		if err != nil {
			return f, err
		}
		bad5, err := s.app.Admin.Logs(ctx, admin.LogsQuery{Limit: 1, From: weekStart, Status: "5xx"})
		if err != nil {
			return f, err
		}
		f.lists = &lists{
			providers: rows, models: models, clientKeys: keys, logs: logs, usageDaily: daily, endpoints: endpoints,
			failed7d: bad4.Total + bad5.Total,
		}

	case "/logs":
		page := s.logPage
		size := s.logPageSize
		if page < 1 {
			page = 1
		}
		if size < 1 {
			size = 20
		}
		q := admin.LogsQuery{Limit: size, Offset: (page - 1) * size}
		if s.logEndpoint != "" && s.logEndpoint != "全部" {
			q.Endpoint = s.logEndpoint
		}
		if s.logStatus != "" && s.logStatus != "全部" {
			q.Status = s.logStatus
		}
		pageData, err := s.app.Admin.Logs(ctx, q)
		if err != nil {
			return f, err
		}
		// The log can shrink under the reader (retention cleanup): an offset
		// past the end lands on the last page that still has rows, so the
		// user sees history instead of an empty page.
		if len(pageData.Rows) == 0 && pageData.Total > 0 && int64(q.Offset) >= pageData.Total {
			page = int((pageData.Total + int64(size) - 1) / int64(size))
			q.Offset = (page - 1) * size
			pageData, err = s.app.Admin.Logs(ctx, q)
			if err != nil {
				return f, err
			}
			f.logPageFix = page
		}
		// The model column shows the display name over the public id.
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		f.lists = &lists{logs: pageData, models: models}

	case "/usage":
		group := store.UsageGroup(s.usageGroup)
		from := s.usageFrom()
		result, err := s.app.Admin.Usage(ctx, admin.UsageQuery{From: from, GroupBy: group})
		if err != nil {
			return f, err
		}
		// The token trend always needs the daily buckets, whatever the table
		// groups by.
		daily, err := s.app.Admin.Usage(ctx, admin.UsageQuery{From: from, GroupBy: store.GroupByDay})
		if err != nil {
			return f, err
		}
		// The share charts aggregate the same window by model and by
		// provider, independent of the table's grouping tab.
		byModel, err := s.app.Admin.Usage(ctx, admin.UsageQuery{From: from, GroupBy: store.GroupByModel})
		if err != nil {
			return f, err
		}
		byProvider, err := s.app.Admin.Usage(ctx, admin.UsageQuery{From: from, GroupBy: store.GroupByProvider})
		if err != nil {
			return f, err
		}
		// The by-provider aggregation carries only provider ids; resolve
		// the names from the catalogue so the chart (and the by-provider
		// table) can label its rows. A provider deleted since its usage
		// was recorded simply stays unnamed here and falls back in the view.
		if providers, err := s.app.Admin.ListProviders(ctx); err == nil {
			names := make(map[int64]string, len(providers))
			for _, p := range providers {
				names[p.ID] = p.Name
			}
			for i := range byProvider.Rows {
				byProvider.Rows[i].ProviderName = names[byProvider.Rows[i].ProviderID]
			}
			for i := range result.Rows {
				if result.Rows[i].ProviderName == "" {
					result.Rows[i].ProviderName = names[result.Rows[i].ProviderID]
				}
			}
		}
		f.lists = &lists{usage: result, usageDaily: daily, usageByModel: byModel, usageByProvider: byProvider}

	case "/providers":
		rows, err := s.app.Admin.ListProviders(ctx)
		if err != nil {
			return f, err
		}
		// The detail drawer reads the selected provider's credential pool and
		// its model chips, so the page carries both alongside the list.
		creds, err := s.app.Admin.ListCredentials(ctx, 0)
		if err != nil {
			return f, err
		}
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		f.lists = &lists{providers: rows, credentials: creds, models: models}

	case "/models":
		// The whole catalogue loads once; the search box filters it locally, so
		// typing never waits on the store and never shows a spinner.
		rows, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		// The discovery dialog picks among providers, so the page needs them too.
		provs, err := s.app.Admin.ListProviders(ctx)
		if err != nil {
			return f, err
		}
		// The cards show their route-model membership count.
		routes, err := s.app.Admin.ListRouteModels(ctx)
		if err != nil {
			return f, err
		}
		f.lists = &lists{models: rows, providers: provs, routeModels: routes}

	case "/route-models":
		// The form picks members from every provider, so the page loads the
		// whole model catalogue alongside the routes.
		routes, err := s.app.Admin.ListRouteModels(ctx)
		if err != nil {
			return f, err
		}
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		// Provider weights multiply member weights under the weighted
		// strategy; the form annotates the product, so it needs them.
		providers, err := s.app.Admin.ListProviders(ctx)
		if err != nil {
			return f, err
		}
		f.lists = &lists{routeModels: routes, models: models, providers: providers}

	case "/chat":
		// The picker is the whole page's input: every provider and its model
		// catalogue, loaded together so choosing one never round-trips.
		provs, err := s.app.Admin.ListProviders(ctx)
		if err != nil {
			return f, err
		}
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		f.lists = &lists{providers: provs, models: models}

	case "/credentials":
		rows, err := s.app.Admin.ListCredentials(ctx, 0)
		if err != nil {
			return f, err
		}
		f.lists = &lists{credentials: rows}

	case "/keys":
		rows, err := s.app.Admin.ListClientKeys(ctx)
		if err != nil {
			return f, err
		}
		// The接入 block suggests the first routable model, so the page also
		// carries the catalogue.
		models, err := s.app.Admin.ListModels(ctx, admin.ModelFilterInput{})
		if err != nil {
			return f, err
		}
		f.lists = &lists{clientKeys: rows, models: models}

	case "/endpoints":
		rows, err := s.app.Admin.ListEndpoints(ctx)
		if err != nil {
			return f, err
		}
		f.lists = &lists{endpoints: rows}

	case "/settings":
		view, err := s.app.Admin.Settings(ctx)
		if err != nil {
			return f, err
		}
		f.settings = &view
	}
	return f, nil
}

func (s *uiState) apply(page string, f fetched) {
	if page == s.page {
		// Data for the page on screen has arrived: its empty states may
		// now speak for themselves.
		s.pageLoaded = true
	}
	if f.overview != nil {
		s.overview = *f.overview
	}
	if f.status != nil {
		s.status2 = *f.status
	}
	if f.adapters != nil {
		s.adapters = f.adapters
	}
	if f.settings != nil {
		s.settings = *f.settings
		s.portText = strconv.Itoa(f.settings.Port)
		s.hostText = f.settings.Host
		s.levelText = f.settings.LogLevel
		s.retentionText = strconv.Itoa(f.settings.LogRetentionDays)
		s.maxInflightTxt = strconv.FormatInt(f.settings.MaxInflight, 10)
		s.defaultModel = f.settings.DefaultModel
		// The watchdogs display in seconds; the config stores milliseconds.
		s.streamIdleText = strconv.FormatInt(f.settings.StreamIdleMs/1000, 10)
		s.nonStreamIdleText = strconv.FormatInt(f.settings.NonStreamIdleMs/1000, 10)
		s.keepAliveText = strconv.FormatInt(f.settings.KeepAliveTimeoutMs/1000, 10)
		s.maxBodyText = strconv.FormatInt(f.settings.MaxBodyMB, 10)
		s.allowAnonymous = f.settings.AllowAnonymous
		s.logFileText = f.settings.LogFile
		s.modelRefreshText = strconv.FormatInt(f.settings.ModelRefreshIntervalMs/1000, 10)
		s.usageRefreshText = strconv.FormatInt(f.settings.AccountUsageRefreshMs/1000, 10)
		s.driftCheckText = strconv.FormatInt(f.settings.DriftCheckIntervalMs/1000, 10)
		s.idleSweepText = strconv.FormatInt(f.settings.IdleWindowSweepInterval/1000, 10)
		s.sessionAffinity = f.settings.Routing.SessionAffinity
		s.sessionTTLText = strconv.Itoa(f.settings.Routing.SessionTTLMinutes)
		s.privacyEnabled = f.settings.Privacy.Enabled
		s.privacyAction = f.settings.Privacy.Action
		if s.privacyAction == "" {
			s.privacyAction = "redact"
		}
		s.privacyRestore = f.settings.Privacy.Restore
		s.privacyKinds = map[string]bool{}
		for _, kind := range privacyKindLabels {
			on, present := f.settings.Privacy.Kinds[kind.Key]
			s.privacyKinds[kind.Key] = !present || on
		}
		s.settingsBase = s.settingsFields()
		if s.settingsSection == "" {
			s.settingsSection = "服务"
		}
	}
	if f.lists == nil {
		return
	}
	switch page {
	case "/":
		s.providers = f.lists.providers
		// The dashboard's recent rows and compare windows ride the same
		// fields the dedicated pages use; leaving the page resets them.
		s.models = f.lists.models
		s.logs = f.lists.logs
		s.usageDaily = f.lists.usageDaily
		s.failed7d = f.lists.failed7d
		s.endpoints = f.lists.endpoints
		s.clientKeys = f.lists.clientKeys
	case "/logs":
		// The fetch may have corrected an out-of-range page (rows deleted
		// under the reader): adopt the page the rows actually came from.
		if f.logPageFix > 0 {
			s.logPage = f.logPageFix
		}
		// The 5s poll must not cancel the row the user is reading: match the
		// selection by request id, and drop it only when the row is gone.
		selected := int64(-1)
		if s.logSel >= 0 && s.logSel < len(s.logs.Rows) {
			selected = s.logs.Rows[s.logSel].ID
		}
		s.logs = f.lists.logs
		s.models = f.lists.models
		s.logSel = -1
		if selected >= 0 {
			for i, row := range s.logs.Rows {
				if row.ID == selected {
					s.logSel = i
					break
				}
			}
		}
	case "/usage":
		s.usage = f.lists.usage
		s.usageDaily = f.lists.usageDaily
		s.usageByModel = f.lists.usageByModel
		s.usageByProvider = f.lists.usageByProvider
	case "/providers":
		// Keep the detail drawer on the same provider across the refresh the
		// way the log drawer does: match by id, not by index. Following the
		// index instead would silently show the next provider after a delete,
		// and the drawer would stay open on a different upstream.
		selectedID := int64(0)
		if s.providerSel >= 0 && s.providerSel < len(s.providers) {
			selectedID = s.providers[s.providerSel].ID
		}
		s.providers = f.lists.providers
		s.credentials = f.lists.credentials
		s.models = f.lists.models
		s.modelsAll = f.lists.models
		s.providerSel = -1
		if selectedID != 0 {
			for i, p := range s.providers {
				if p.ID == selectedID {
					s.providerSel = i
					break
				}
			}
		}
	case "/models":
		s.modelsAll = f.lists.models
		s.filterModels()
		s.providers = f.lists.providers
		s.routeModels = f.lists.routeModels
	case "/route-models":
		s.routeModels = f.lists.routeModels
		s.models = f.lists.models
		s.modelsAll = f.lists.models
		s.providers = f.lists.providers
	case "/chat":
		s.providers = f.lists.providers
		s.models = f.lists.models
		s.modelsAll = f.lists.models
		s.chatSyncSelection()

	case "/credentials":
		s.credentials = f.lists.credentials
		if s.credSel >= len(s.credentials) {
			s.credSel = -1
		}
	case "/keys":
		s.clientKeys = f.lists.clientKeys
		s.models = f.lists.models
		s.modelsAll = f.lists.models
		if s.keySel >= len(s.clientKeys) {
			s.keySel = -1
		}
	case "/endpoints":
		s.endpoints = f.lists.endpoints
	}
}
