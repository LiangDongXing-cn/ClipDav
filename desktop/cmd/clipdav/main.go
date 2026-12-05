package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"clipdav/internal/autostart"
	"clipdav/internal/clipboard"
	"clipdav/internal/config"
	"clipdav/internal/gui"
	"clipdav/internal/singleinstance"
	"clipdav/internal/syncer"
	"clipdav/internal/tray"
)

const appVersion = "1.0.10"

func main() {
	configFlag := flag.String("config", "", "Path to config.json")
	initFlag := flag.Bool("init", false, "Create default config file if missing and exit")
	guiFlag := flag.Bool("gui", false, "Open desktop settings GUI window in a standalone process (Windows)")
	headlessFlag := flag.Bool("headless", false, "Run without system tray icon")
	versionFlag := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("ClipDav %s (%s/%s)\n", appVersion, runtime.GOOS, runtime.GOARCH)
		return
	}

	cfgPath := *configFlag
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultPath()
		if err != nil {
			log.Fatalf("resolve default config path: %v", err)
		}
	}

	cfg, created, err := config.EnsureConfig(cfgPath)
	if err != nil {
		log.Fatalf("load config %s: %v", cfgPath, err)
	}
	if created {
		log.Printf("Created template config at %s", cfgPath)
	}
	if *initFlag {
		fmt.Printf("Config ready at %s\n", cfgPath)
		return
	}

	if *guiFlag {
		if err := gui.RunSettings(cfgPath); err != nil {
			log.Fatalf("open settings GUI: %v", err)
		}
		return
	}

	// Tune Go GC aggressively for minimal background service RAM footprint.
	debug.SetGCPercent(50)

	guard, err := singleinstance.Acquire()
	if err != nil {
		if runtime.GOOS == "windows" && !*headlessFlag {
			_ = gui.LaunchProcess(cfgPath)
			return
		}
		log.Fatalf("%v", err)
	}
	defer guard.Release()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cb := clipboard.New()
	autoMgr := autostart.New(cfgPath)

	var trayUI tray.Tray
	engine, err := syncer.NewEngine(cb, cfg, func(st syncer.StatusInfo) {
		if trayUI != nil {
			trayUI.UpdateState(st.State, st.Message)
		}
	})
	if err != nil {
		log.Fatalf("init sync engine: %v", err)
	}

	if !*headlessFlag {
		callbacks := tray.Callbacks{
			OnOpenSettings: func() {
				_ = gui.LaunchProcess(cfgPath)
			},
			OnSyncNow: func() {
				if err := engine.SyncNow(ctx); err != nil {
					log.Printf("manual sync error: %v", err)
				}
			},
			OnTogglePause: func() bool {
				next := !engine.IsPaused()
				engine.SetPaused(next)
				return next
			},
			IsPaused: engine.IsPaused,
			OnToggleAutostart: func() (bool, error) {
				on, err := autoMgr.IsEnabled()
				if err != nil {
					return false, err
				}
				if on {
					return false, autoMgr.Disable()
				}
				return true, autoMgr.Enable()
			},
			IsAutostart: func() bool {
				on, _ := autoMgr.IsEnabled()
				return on
			},
			OnOpenConfig: func() {
				openFile(cfgPath)
			},
			OnReloadConfig: func() {
				newCfg, err := config.Load(cfgPath)
				if err != nil {
					log.Printf("reload config failed: %v", err)
					return
				}
				if err := engine.Reload(newCfg); err != nil {
					log.Printf("apply config failed: %v", err)
				}
			},
			OnQuit: cancel,
		}
		trayUI = tray.New(callbacks)
		st := engine.Status()
		trayUI.UpdateState(st.State, st.Message)
	}

	engineDone := make(chan error, 1)
	go func() {
		engineDone <- engine.Start(ctx)
	}()

	if !cfg.IsConfigured() && !*headlessFlag && runtime.GOOS == "windows" {
		_ = gui.LaunchProcess(cfgPath)
	}

	if trayUI != nil {
		if err := trayUI.Run(ctx); err != nil {
			log.Printf("tray exited: %v", err)
		}
		cancel()
	} else {
		<-ctx.Done()
	}
	<-engineDone
}

func openFile(path string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "start", "", path)
	} else {
		cmd = exec.Command("xdg-open", path)
	}
	_ = cmd.Start()
}
