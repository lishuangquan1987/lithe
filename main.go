package main

import (
	"context"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// main reads the settings synchronously before the event loop starts, then the
// view creates the app and its signals once. The app is kept so the config
// saver can flush its last snapshot after the window loop ends.
func main() {
	dir, dirErr := defaultConfigDir()
	cfg := defaultConfig()
	notice := configNoticeNone
	cfgPath := ""
	if dirErr != nil {
		log.Printf("lithe: %v", dirErr)
	} else {
		cfgPath = configPathFrom(dir)
		cfg, notice = loadConfigAt(cfgPath, time.Now())
	}

	saver := newConfigSaver(cfgPath, cfg, 300*time.Millisecond, saveConfigAtomic)
	runner := newGitRunner()
	svc := newGitService(runner)

	var running *app
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Lithe",
			Width:     1080,
			Height:    700,
			MinWidth:  720,
			MinHeight: 480,
			// Opens where the user left it last time.
			StateKey: "main",
			Content: ui.View(func() {
				a := newApp(cfg, saver, runner, svc, realSchedulerClock{})
				a.configNotice = notice
				a.themeDark = mygo.Theme.IsDark
				a.start()
				running = a
				a.view()
			}),
		})
	})

	runErr := mygo.App.Run()
	if running != nil {
		running.shutdown()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = saver.Close(ctx)
		cancel()
	}
	if runErr != nil {
		log.Fatal(runErr)
	}
}
