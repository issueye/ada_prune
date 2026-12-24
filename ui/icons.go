package ui

import (
	gui "github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// The icon set is Onevra's Lucide collection, shared by the navigation rail,
// the page chrome and the action buttons. One family with one stroke weight
// means a glyph cannot quietly change weight from page to page.
//
// Each accessor returns the same lazily parsed SVG; gui.Icon recolors its
// strokes in the currentColor of the text beside it.

func iconDashboard() *gui.SVG    { return lucide.LayoutGrid() }
func iconLogs() *gui.SVG         { return lucide.List() }
func iconUsage() *gui.SVG        { return lucide.ChartColumn() }
func iconProviders() *gui.SVG    { return lucide.Server() }
func iconModels() *gui.SVG       { return lucide.Box() }
func iconRoutes() *gui.SVG       { return lucide.Route() }
func iconCredentials() *gui.SVG  { return lucide.KeyRound() }
func iconKeys() *gui.SVG         { return lucide.ShieldCheck() }
func iconEndpoints() *gui.SVG    { return lucide.Globe() }
func iconSettings() *gui.SVG     { return lucide.SlidersHorizontal() }
func iconAbout() *gui.SVG        { return lucide.Info() }
func iconClose() *gui.SVG        { return lucide.X() }
func iconRefresh() *gui.SVG      { return lucide.RefreshCw() }
func iconPlus() *gui.SVG         { return lucide.Plus() }
func iconDownload() *gui.SVG     { return lucide.Download() }
func iconCopy() *gui.SVG         { return lucide.Copy() }
func iconSearch() *gui.SVG       { return lucide.Search() }
func iconChevronLeft() *gui.SVG  { return lucide.ChevronLeft() }
func iconChevronRight() *gui.SVG { return lucide.ChevronRight() }
func iconCheck() *gui.SVG        { return lucide.Check() }
func iconWarning() *gui.SVG      { return lucide.TriangleAlert() }
func iconExternal() *gui.SVG     { return lucide.ExternalLink() }
func iconTrash() *gui.SVG        { return lucide.Trash() }
func iconChevronUp() *gui.SVG    { return lucide.ChevronUp() }
func iconChevronDown() *gui.SVG  { return lucide.ChevronDown() }
func iconChat() *gui.SVG         { return lucide.MessageSquare() }
func iconSend() *gui.SVG         { return lucide.ArrowUp() }
func iconUndo() *gui.SVG         { return lucide.RotateCcw() }
func iconTheme(dark bool) *gui.SVG {
	if dark {
		return lucide.Sun()
	}
	return lucide.Moon()
}
func iconSidebarClose() *gui.SVG   { return lucide.PanelLeftClose() }
func iconSidebarOpen() *gui.SVG    { return lucide.PanelLeftOpen() }
func iconSearchField() *gui.SVG    { return lucide.Search() }
func iconEmptyState() *gui.SVG     { return lucide.Sparkles() }
func iconMini() *gui.SVG           { return lucide.PictureInPicture2() }
func iconLock() *gui.SVG           { return lucide.Lock() }
func iconMore() *gui.SVG           { return lucide.Ellipsis() }
func iconChevronsUpDown() *gui.SVG { return lucide.ChevronsUpDown() }
