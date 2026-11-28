// Command wordlawn launches the Wordlawn desktop and server GUI application powered by Go, Wails v3, and Svelte 5.
package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"wordlawn/build"
	"wordlawn/cmd/wordlawn/app"
)

//go:generate go run ./internal/winrsrc -icon ../../build/appicon.png -manifest ../../build/windows/wordlawn.exe.manifest -info ../../build/windows/info.json -arch amd64 -out rsrc_windows_amd64.syso

//go:embed all:frontend/dist
var assets embed.FS

// wailsHostBridge connects the testable app.State services to the live Wails v3 runtime.
type wailsHostBridge struct {
	wailsApp *application.App
	mainWin  *application.WebviewWindow
}

func (b *wailsHostBridge) EmitEvent(name string, data any) {
	if b.wailsApp != nil && b.wailsApp.Event != nil {
		b.wailsApp.Event.Emit(name, data)
	}
}

func (b *wailsHostBridge) OpenURL(url string) error {
	sanitized, err := application.ValidateAndSanitizeURL(url)
	if err != nil {
		return err
	}
	if b.wailsApp != nil && b.wailsApp.Browser != nil {
		return b.wailsApp.Browser.OpenURL(sanitized)
	}
	return nil
}

func (b *wailsHostBridge) OpenDirectory(dir string) error {
	cleanDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(cleanDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a directory: %s", cleanDir)
	}
	return openDirectoryInFileManager(cleanDir)
}

func (b *wailsHostBridge) PickDictionaryFiles() ([]string, error) {
	if b.wailsApp == nil || b.wailsApp.Dialog == nil {
		return nil, nil
	}
	dlg := b.wailsApp.Dialog.OpenFile().
		SetTitle("Add Wordlawn Dictionary (.wld)").
		AddFilter("Wordlawn Dictionary (*.wld)", "*.wld;*.WLD").
		AddFilter("All Files (*.*)", "*.*")
	if b.mainWin != nil {
		dlg.AttachToWindow(b.mainWin)
	}
	return dlg.PromptForMultipleSelection()
}

func (b *wailsHostBridge) PickDictionaryDirectory() (string, error) {
	if b.wailsApp == nil || b.wailsApp.Dialog == nil {
		return "", nil
	}
	dlg := b.wailsApp.Dialog.OpenFile().
		SetTitle("Add All Dictionaries from Directory").
		CanChooseDirectories(true).
		CanChooseFiles(false)
	if b.mainWin != nil {
		dlg.AttachToWindow(b.mainWin)
	}
	return dlg.PromptForSingleSelection()
}

func (b *wailsHostBridge) PickInputSourceFile() (string, error) {
	if b.wailsApp == nil || b.wailsApp.Dialog == nil {
		return "", nil
	}
	dlg := b.wailsApp.Dialog.OpenFile().
		SetTitle("Select Word List or Dictionary Source").
		AddFilter("Dictionary Sources (*.txt, *.tsv, *.tsd, *.lst)", "*.txt;*.TXT;*.tsv;*.TSV;*.tsd;*.TSD;*.lst;*.LST").
		AddFilter("All Files (*.*)", "*.*")
	if b.mainWin != nil {
		dlg.AttachToWindow(b.mainWin)
	}
	return dlg.PromptForSingleSelection()
}

func (b *wailsHostBridge) PickFrequencyFile() (string, error) {
	if b.wailsApp == nil || b.wailsApp.Dialog == nil {
		return "", nil
	}
	dlg := b.wailsApp.Dialog.OpenFile().
		SetTitle("Select Frequency TSV File").
		AddFilter("Frequency Files (*.tsv, *.txt)", "*.tsv;*.TSV;*.txt;*.TXT").
		AddFilter("All Files (*.*)", "*.*")
	if b.mainWin != nil {
		dlg.AttachToWindow(b.mainWin)
	}
	return dlg.PromptForSingleSelection()
}

func (b *wailsHostBridge) PickSaveDictionaryFile(defaultDir, defaultName string) (string, error) {
	if b.wailsApp == nil || b.wailsApp.Dialog == nil {
		return "", nil
	}
	dlg := b.wailsApp.Dialog.SaveFile().
		SetMessage("Save Wordlawn Dictionary (.wld)").
		AddFilter("Wordlawn Dictionary (*.wld)", "*.wld;*.WLD").
		CanCreateDirectories(true)
	if defaultDir != "" {
		dlg.SetDirectory(defaultDir)
	}
	if defaultName != "" {
		dlg.SetFilename(defaultName)
	}
	if b.mainWin != nil {
		dlg.AttachToWindow(b.mainWin)
	}
	return dlg.PromptForSingleSelection()
}

func newServices(state *app.State) (
	*app.DictionaryService,
	*app.ToolsService,
	*app.SearchService,
	*app.LookupService,
	*app.ProfileService,
	[]application.Service,
) {
	dictSvc := app.NewDictionaryService(state)
	toolsSvc := app.NewToolsService(state)
	searchSvc := app.NewSearchService(state)
	lookupSvc := app.NewLookupService(state)
	profileSvc := app.NewProfileService(state)

	services := []application.Service{
		application.NewService(dictSvc),
		application.NewService(toolsSvc),
		application.NewService(searchSvc),
		application.NewService(lookupSvc),
		application.NewService(profileSvc),
	}
	return dictSvc, toolsSvc, searchSvc, lookupSvc, profileSvc, services
}

func buildAppMenu(
	wailsApp *application.App,
	dictSvc *app.DictionaryService,
	searchSvc *app.SearchService,
) *application.Menu {
	menu := wailsApp.Menu.New()
	if runtime.GOOS == "darwin" {
		menu.AddRole(application.AppMenu)
	}

	// Dispatch modal file dialogs off the OS UI thread so synchronous dialog waits never deadlock.
	fileMenu := menu.AddSubmenu("File")
	fileMenu.Add("Add Dictionary (.wld)...").
		SetAccelerator("CmdOrCtrl+O").
		OnClick(func(*application.Context) {
			go func() {
				if _, err := dictSvc.BrowseAndAddDictionaries(context.Background()); err != nil {
					log.Printf("wordlawn: add dictionaries: %v", err)
				}
			}()
		})
	fileMenu.Add("Add All from Directory...").
		OnClick(func(*application.Context) {
			go func() {
				if _, err := dictSvc.BrowseAndAddDirectory(context.Background()); err != nil {
					log.Printf("wordlawn: add directory: %v", err)
				}
			}()
		})
	fileMenu.Add("Build Dictionary (.wld)...").
		SetAccelerator("CmdOrCtrl+Shift+B").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIOpenDictBuilder, nil)
		})
	fileMenu.AddSeparator()
	fileMenu.Add("Settings...").
		SetAccelerator("CmdOrCtrl+,").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIOpenSettings, nil)
		})
	fileMenu.AddSeparator()
	fileMenu.Add("Quit").
		SetAccelerator("CmdOrCtrl+Q").
		OnClick(func(*application.Context) {
			wailsApp.Quit()
		})

	menu.AddRole(application.EditMenu)

	searchMenu := menu.AddSubmenu("Search")
	searchMenu.Add("Word / Tuple Mode").
		SetAccelerator("CmdOrCtrl+W").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetMode, "word")
		})
	searchMenu.Add("Phrase Mode ($phrase)").
		SetAccelerator("CmdOrCtrl+P").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetMode, "phrase")
		})
	searchMenu.Add("Focus Query Bar").
		SetAccelerator("CmdOrCtrl+F").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIFocusQuery, nil)
		})
	searchMenu.Add("Toggle Query Plan").
		SetAccelerator("CmdOrCtrl+E").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUITogglePlan, nil)
		})
	searchMenu.AddSeparator()
	searchMenu.Add("Cancel Active Search").
		OnClick(func(*application.Context) {
			searchSvc.CancelSearch(0)
		})

	viewMenu := menu.AddSubmenu("View")
	viewMenu.Add("Separate Tiled Panes (1-Slot)").
		SetAccelerator("CmdOrCtrl+1").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetLayout, "tiled")
		})
	viewMenu.Add("Unified Ranked List").
		SetAccelerator("CmdOrCtrl+2").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetLayout, "unified")
		})
	viewMenu.Add("Toggle Dictionaries Panel").
		SetAccelerator("CmdOrCtrl+B").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIToggleSidebar, nil)
		})
	viewMenu.Add("Toggle Definitions Panel").
		SetAccelerator("CmdOrCtrl+D").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIToggleDefinitions, nil)
		})
	viewMenu.AddSeparator()
	viewMenu.Add("Query Syntax Reference").
		SetAccelerator("F1").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIToggleCheatsheet, nil)
		})
	viewMenu.Add("Customize Fonts...").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIOpenFontSettings, nil)
		})
	themeMenu := viewMenu.AddSubmenu("Theme")
	themeMenu.Add("Dark").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetTheme, "dark")
		})
	themeMenu.Add("Light").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetTheme, "light")
		})
	themeMenu.Add("System").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUISetTheme, "system")
		})
	viewMenu.AddSeparator()
	viewMenu.Add("Zoom In").
		SetAccelerator("CmdOrCtrl+=").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIZoom, "in")
		})
	viewMenu.Add("Zoom Out").
		SetAccelerator("CmdOrCtrl+-").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIZoom, "out")
		})
	viewMenu.Add("Actual Size").
		SetAccelerator("CmdOrCtrl+0").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIZoom, "reset")
		})

	helpMenu := menu.AddSubmenu("Help")
	helpMenu.Add("About Wordlawn").
		OnClick(func(*application.Context) {
			wailsApp.Event.Emit(app.EventUIOpenAbout, nil)
		})

	return menu
}

func main() {
	cfgPath := strings.TrimSpace(os.Getenv("WORDLAWN_CONFIG"))
	restrictHostIO := serverModeBuild && !app.ServerHostIOAllowedFromEnv()
	state, err := app.NewStateWithOptions(cfgPath, nil, restrictHostIO)
	if err != nil {
		log.Fatalf("wordlawn: failed to initialize state: %v", err)
	}

	dictSvc, _, searchSvc, _, profileSvc, services := newServices(state)

	wailsApp := application.New(application.Options{
		Name:        "Wordlawn",
		Description: "High-speed relational wordplay, crossword, anagram, and multi-word dictionary search",
		Icon:        build.AppIcon,
		Services:    services,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: func() {
			app.ShutdownSearch(searchSvc)
			_ = state.Close()
		},
	})

	bgColour := application.NewRGB(2, 6, 23)
	if profileSvc.GetConfig().Theme == "light" {
		bgColour = application.NewRGB(255, 255, 255)
	}

	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "Wordlawn",
		Width:            1360,
		Height:           860,
		MinWidth:         640,
		MinHeight:        480,
		BackgroundColour: bgColour,
		URL:              "/",
		Linux: application.LinuxWindow{
			Icon: build.AppIcon,
		},
	})

	state.SetBridge(&wailsHostBridge{
		wailsApp: wailsApp,
		mainWin:  mainWin,
	})

	wailsApp.Menu.SetApplicationMenu(buildAppMenu(wailsApp, dictSvc, searchSvc))

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
