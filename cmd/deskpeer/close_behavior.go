package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"
)

const closeToTrayPreference = "close_to_tray"

var (
	appGetCloseToTrayPref = func(dst *bool) bool { return preferences.Get(closeToTrayPreference, dst) }
	appSetCloseToTrayPref = func(v bool) error { return preferences.Set(closeToTrayPreference, v) }
)

func (a *app) loadClosePreference() {
	switch normalizeCloseBehaviorPref(a.localPrefs.CloseBehavior) {
	case "tray":
		a.closeBehaviorChosen = true
		a.closeToTray = true
		a.closeBehavior = 0
		return
	case "exit":
		a.closeBehaviorChosen = true
		a.closeToTray = false
		a.closeBehavior = 1
		return
	}

	var savedToTray bool
	if appGetCloseToTrayPref(&savedToTray) {
		a.closeBehaviorChosen = true
		a.closeToTray = savedToTray
		if savedToTray {
			a.closeBehavior = 0
			a.localPrefs.CloseBehavior = "tray"
		} else {
			a.closeBehavior = 1
			a.localPrefs.CloseBehavior = "exit"
		}
		if err := saveLocalPrefs(a.localPrefs); err != nil {
			log.Printf("migrate close behavior preference: %v", err)
		}
		return
	}

	a.closeBehaviorChosen = false
	a.closeToTray = false
	a.closeBehavior = -1
}

func (a *app) setCloseBehavior(index int) {
	a.closeBehavior = index
	a.closeToTray = index == 0
	a.closeBehaviorChosen = true
	if a.closeToTray {
		a.localPrefs.CloseBehavior = "tray"
	} else {
		a.localPrefs.CloseBehavior = "exit"
	}
	if err := saveLocalPrefs(a.localPrefs); err != nil {
		log.Printf("save local close behavior: %v", err)
	}
	if err := appSetCloseToTrayPref(a.closeToTray); err != nil {
		log.Printf("save close behavior: %v", err)
	}
	if !a.closeToTray {
		a.destroyTray()
	}
}

func (a *app) confirmFirstCloseBehavior(minimizeToTray bool) {
	a.closePromptOpen = false
	if minimizeToTray {
		a.setCloseBehavior(0)
		a.hideToTray()
		return
	}
	a.setCloseBehavior(1)
	a.beginQuit()
}

func (a *app) handleWindowClose(e *mygo.CloseEvent) {
	if a.quitting.Load() {
		a.destroyTray()
		return
	}
	if !a.closeBehaviorChosen {
		e.PreventDefault()
		a.closePromptOpen = true
		a.showMainWindow()
		a.update(func() {})
		return
	}
	if !a.closeToTray {
		a.beginQuit()
		return
	}
	if a.hostApprovalOpen {
		e.PreventDefault()
		a.showMainWindow()
		if a.win != nil {
			a.win.Focus()
		}
		return
	}
	e.PreventDefault()
	// Hiding a window that still owns a fullscreen space leaves an empty black
	// fullscreen space behind, so leave full screen first.
	runAfterLeavingFullscreen(a.win, a.hideToTray)
}

func (a *app) closeBehaviorPromptModal(c *ui.Context, p palette) {
	if !a.closePromptOpen {
		return
	}
	open := true
	modal := ui.DialogBase(c, &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(10, 8, 14, 0.56))
		panel.
			Width(420).
			MaxWidthPercent(92).
			Padding(20).
			Gap(14).
			Background(p.CardBG).
			Border(1, p.Border).
			Radius(16).
			Shadow(0, 16, 40, 0, ui.RGBA(0, 0, 0, 0.42)).
			Children(func() {
				tText(c, "When closing DeskPeer").FontSize(16).FontWeight(700).TextColor(p.Text)
				tText(c, "Choose what happens when you click the close button. Your choice will be saved and can be changed anytime in Settings.").FontSize(12).LineHeight(1.45).TextColor(p.TextMuted)
				ui.Column(c).WidthPercent(100).Gap(8).Children(func() {
					closeChoiceCard(c, p, "Minimize to tray", "Keep DeskPeer running in the system tray to stay reachable.", true, func() {
						a.confirmFirstCloseBehavior(true)
					})
					closeChoiceCard(c, p, "Exit directly", "Close DeskPeer and stop the background remote agent.", false, func() {
						a.confirmFirstCloseBehavior(false)
					})
				})
				ui.Row(c).WidthPercent(100).Gap(8).Justify(ui.End).Children(func() {
					secondaryButton(c, p, "Cancel", nil, false, func() {
						a.closePromptOpen = false
					}).Height(32)
				})
			})
	})
	modal.Label(tr("When closing DeskPeer"))
	if !open || modal.Dismissed() {
		a.closePromptOpen = false
	}
}

func closeChoiceCard(c *ui.Context, p palette, titleKey, subtitleKey string, recommended bool, onClick func()) {
	title := tr(titleKey)
	subtitle := tr(subtitleKey)
	btn := ui.ButtonBase(c).
		Label(title + " — " + subtitle).
		WidthPercent(100).
		Padding(11, 13).
		Radius(12).
		AlignItems(ui.Start)
	if recommended {
		btn.AutoFocus()
	}
	bg := p.FlatButtonBG
	border := p.Border
	if recommended {
		bg = p.AccentSoft
		border = p.AccentSoftBorder
	}
	if btn.Pressed() {
		bg = p.SurfacePressed
	} else if btn.Hovered() {
		bg = p.FlatButtonHoverBG
	}
	btn.Background(bg).Border(1, border).Children(func() {
		ui.Column(c).WidthPercent(100).Gap(3).Children(func() {
			titleColor := p.Text
			if recommended {
				titleColor = p.AccentOnSurface
			}
			ui.Text(c, title).FontSize(13).FontWeight(650).TextColor(titleColor)
			ui.Text(c, subtitle).FontSize(11).LineHeight(1.4).TextColor(p.TextMuted)
		})
	})
	if btn.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *app) isUIVisible() bool {
	return !a.quitting.Load() && !a.mainWinHidden.Load()
}

type trayController interface {
	SetMenu(*mygo.Menu)
	PopUpMenu()
	OnClick(func()) func()
	OnRightClick(func()) func()
	Destroy()
}

func (a *app) hideToTray() {
	a.mainWinHidden.Store(true)
	if a.hideToTrayFn != nil {
		a.hideToTrayFn()
		return
	}
	if err := a.ensureTray(); err != nil {
		log.Printf("tray: %v", err)
		if a.win != nil {
			a.win.Minimize()
		}
		return
	}
	if a.win != nil {
		a.win.Hide()
	}
}

func (a *app) ensureTray() error {
	if a.tray != nil {
		return nil
	}
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return fmt.Errorf("resources: %w", err)
	}
	icon, err := os.ReadFile(filepath.Join(dir, "icon.png"))
	if err != nil {
		return fmt.Errorf("icon: %w", err)
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "deskpeer-main",
		Icon:    icon,
		ToolTip: "DeskPeer",
	})
	if err != nil {
		return err
	}
	a.configureTray(tray, runtime.GOOS)
	a.tray = tray
	return nil
}

func (a *app) configureTray(tray trayController, goos string) {
	if tray == nil {
		return
	}
	switch goos {
	case "linux":
		tray.SetMenu(a.trayMenu())
	case "windows":
		tray.OnClick(a.showMainWindow)
		tray.OnRightClick(func() {
			if a.quitting.Load() {
				tray.SetMenu(nil)
				return
			}
			// MyGo's Windows backend opens t.menu itself right after
			// RightClicked() returns; calling PopUpMenu() here would show a
			// second menu if Quit/Destroy clears the tray during the first.
			tray.SetMenu(a.trayMenu())
		})
	default:
		tray.OnClick(a.showMainWindow)
		tray.OnRightClick(func() {
			if a.quitting.Load() {
				return
			}
			tray.SetMenu(a.trayMenu())
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}
}

func (a *app) trayMenu() *mygo.Menu {
	var items []*mygo.MenuItem
	if a.hostSessionActive {
		if a.hostSession.SessionID != "" {
			if a.hostSessionOverlayHiddenID == a.hostSession.SessionID {
				items = append(items, &mygo.MenuItem{
					Label: tr("Show floating dock"),
					Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.restoreHostSessionOverlay) },
				})
			} else {
				items = append(items, &mygo.MenuItem{
					Label: tr("Hide floating dock"),
					Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.hideCurrentHostSessionOverlay) },
				})
			}
		}
		items = append(items,
			&mygo.MenuItem{
				Label: tr("Disconnect remote session"),
				Click: func(*mygo.MenuItem, *mygo.Window) { a.update(a.disconnectHostSession) },
			},
			mygo.Separator(),
		)
	}
	if h := a.currentLocalHostHealth(); h.Offline {
		items = append(items,
			&mygo.MenuItem{
				Label: tr("Host service offline — Fix…"),
				Click: func(*mygo.MenuItem, *mygo.Window) {
					a.showMainWindow()
					a.update(a.openLocalHostGuide)
				},
			},
			mygo.Separator(),
		)
	}
	items = append(items,
		&mygo.MenuItem{Label: tr("Open DeskPeer"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showMainWindow() }},
		mygo.Separator(),
		&mygo.MenuItem{Label: tr("Quit DeskPeer"), Click: func(*mygo.MenuItem, *mygo.Window) { a.quitFromTray() }},
	)
	return mygo.NewMenu(items)
}

func (a *app) showMainWindow() {
	if a.quitting.Load() {
		return
	}
	wasHidden := a.mainWinHidden.Swap(false)
	if a.win != nil {
		if a.win.IsMinimized() {
			a.win.Restore()
		}
		a.win.Show()
		a.win.Focus()
	}
	if wasHidden && a.client != nil {
		a.pingSignalingNow()
	}
}

func (a *app) beginQuit() {
	a.quitting.Store(true)
	a.destroyTray()
	a.destroyHostSessionOverlay()
	a.quitApplication()
}

func (a *app) quitApplication() {
	if a.quitAppFn != nil {
		a.quitAppFn()
		return
	}
	mygo.App.Quit()
}

func (a *app) quitFromTray() {
	a.beginQuit()
}

func (a *app) destroyTray() {
	if a.tray == nil {
		return
	}
	a.tray.SetMenu(nil)
	a.tray.Destroy()
	a.tray = nil
}
