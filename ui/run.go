package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"

	"github.com/learningdog1/ada_prune/internal/app"
)

// Run starts the desktop application and blocks until it quits.
//
// The gateway runs in this process: closing the window hides it, the tray keeps
// it reachable, and only Quit stops the service.
func Run() error {
	// A second launch shows the running instance and exits.
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}

	userData, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return fmt.Errorf("desktop: resolve user data directory: %w", err)
	}
	a, err := app.New(app.Options{DataDir: filepath.Join(userData, "data")})
	if err != nil {
		return err
	}
	defer a.Close()

	// The gateway answers on this process's listener. Bind before the window
	// shows, so the footer and the tray advertise an address that actually
	// responds; app.New only prepares the server, the caller owns the listener.
	cfg := a.Cfg.Get()
	ln, boundPort, err := a.ListenScanning(cfg.Host, cfg.Port)
	if err != nil {
		return fmt.Errorf("desktop: bind %s:%d: %w", cfg.Host, cfg.Port, err)
	}
	// Refuse a non-loopback bind without an admin token before any window
	// exists: Serve runs in a goroutine, and its immediate refusal would
	// otherwise race window creation and leave a live window advertising a
	// dead gateway.
	if err := a.CheckServe(ln); err != nil {
		_ = ln.Close()
		return fmt.Errorf("desktop: %w（请设置 PRUNE_ADMIN_TOKEN，或把监听地址改回 127.0.0.1）", err)
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- a.Serve(ln) }()

	state := newUIState(a)
	state.boundHost = cfg.Host
	state.boundPort = boundPort
	clipboardEndpoint = state.endpoint()

	var (
		win      *mygo.Window
		tray     *mygo.Tray
		quitting bool
		// serveErrPending holds a serve failure that arrived before the
		// window existed; WhenReady flashes it on the first frame.
		serveErrPending error
	)

	showWindow := func() {
		if win == nil || win.IsDestroyed() {
			return
		}
		win.Show()
		win.Focus()
	}

	quit := func() {
		quitting = true
		// The mini window goes first: it floats over other apps and must
		// not outlive the gateway it reports on.
		state.closeMini()
		if tray != nil {
			tray.Destroy()
		}
		if win != nil && !win.IsDestroyed() {
			win.Close()
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = a.Shutdown(shutdownCtx)
		mygo.App.Quit()
	}

	newWindow := func() *mygo.Window {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:  "AdaPrune",
			Width:  1440,
			Height: 900,
			// Room for the sidebar and two card columns; the folded rail and
			// the wrapped KPI band keep a 768-wide portrait window readable.
			MinWidth: 720, MinHeight: 640,
			// The view draws the title bar itself (see uiState.titleBar).
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			TitleBarHeight:  44,
			BackgroundColor: "#FCFBF9",
			Content:         gui.View(state.view),
		})
		w.OnClose(func(e *mygo.CloseEvent) {
			// Closing the window hides it: the gateway and the tray keep running.
			if !quitting {
				e.PreventDefault()
				w.Hide()
			}
		})
		state.win = w
		return w
	}

	mygo.App.WhenReady(func() {
		win = newWindow()
		if boundPort != cfg.Port {
			state.flash(fmt.Sprintf("端口 %d 被占用，服务改用 %d", cfg.Port, boundPort), true)
		}
		if serveErrPending != nil {
			state.flash("服务已停止: "+serveErrPending.Error(), true)
			serveErrPending = nil
		}
		state.reloadQuiet()

		miniEnabled := func() bool { return state.mini.prefs.Enabled }
		installed, trayErr := setUpTray(showWindow, state.toggleMini, miniEnabled, quit)
		if trayErr != nil {
			// A session without a tray is still a working app.
			state.flash("系统托盘不可用: "+trayErr.Error(), true)
		} else {
			tray = installed
		}
		// Keep the tray's 显示/隐藏小窗 label honest when the toggle comes
		// from the title bar, the settings page or the card itself.
		state.onMiniEnabledChanged = func() {
			if tray != nil {
				tray.SetMenu(trayMenu(showWindow, state.toggleMini, miniEnabled, quit))
			}
		}
		// Restore the mini window if it was on when the app last quit. It
		// polls on its own, so it keeps working with the main window
		// hidden in the tray.
		if state.mini.prefs.Enabled {
			state.showMini()
		}

		// A slow poll keeps the dashboard honest without a visible spinner. The
		// log tail honors its switch: off means the table only moves when the
		// user refreshes.
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				if win == nil || win.IsDestroyed() {
					return
				}
				win.Update(func() {
					switch state.page {
					case "/":
						state.reloadQuiet()
					case "/logs":
						// The tail follows page 1 only: a reader on an older
						// page must not watch the rows shift under them.
						if state.liveTail && state.logPage == 1 {
							state.reloadQuiet()
						}
					}
				})
			}
		}()
	})

	// A serve failure (a listener gone bad, a panic in the HTTP stack) must not
	// pass silently: the window stays up, so surface why clients fail. Serve
	// returns nil on the quit path's Shutdown.
	go func() {
		serveErr := <-serveDone
		if serveErr == nil || quitting {
			return
		}
		_ = ln.Close()
		if win != nil && !win.IsDestroyed() {
			win.Update(func() {
				state.flash("服务已停止: "+serveErr.Error(), true)
			})
		} else {
			serveErrPending = serveErr
		}
	}()

	if err := mygo.App.Run(); err != nil {
		return err
	}
	quitting = true
	return nil
}
