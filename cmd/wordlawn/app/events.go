// Package app implements the testable Wails v3 backend services for Wordlawn's desktop and server UI.
package app

// Canonical Wails v3 event names shared between Go services, main.go menus, and the Svelte 5 frontend.
const (
	EventSearchBatch     = "search:batch"
	EventSearchProgress  = "search:progress"
	EventSearchComplete  = "search:complete"
	EventSearchError     = "search:error"
	EventSearchCancelled = "search:cancelled"

	EventDictsUpdated  = "dicts:updated"
	EventBuildProgress = "build:progress"

	EventUIOpenSettings     = "ui:open-settings"
	EventUIOpenFontSettings = "ui:open-font-settings"
	EventUIOpenAbout        = "ui:open-about"
	EventUIOpenDictBuilder  = "ui:open-dict-builder"
	EventUISetMode          = "ui:set-mode"
	EventUISetLayout        = "ui:set-layout"
	EventUIToggleCheatsheet = "ui:toggle-cheatsheet"
	EventUIToggleSidebar    = "ui:toggle-sidebar"
	EventUIToggleDefinitions = "ui:toggle-definitions"
	EventUITogglePlan       = "ui:toggle-plan"
	EventUIFocusQuery       = "ui:focus-query"
	EventUISetTheme         = "ui:set-theme"
	EventUIZoom             = "ui:zoom"
)
