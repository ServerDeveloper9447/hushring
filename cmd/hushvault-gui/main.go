package main

import (
	"log"

	_ "github.com/gogpu/gg/gpu"

	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/app"
	"github.com/gogpu/ui/desktop"
	"github.com/gogpu/ui/theme/devtools"
	"github.com/gogpu/ui/widget"
)

func main() {
	dt := devtools.NewDarkTheme(devtools.WithAccentColor(widget.Hex(0x3B9B7E)))

	ggApp := gogpu.NewApp(gogpu.DefaultConfig().
		WithTitle("HushVault").
		WithSize(980, 620))

	ui := app.New(
		app.WithWindowProvider(ggApp),
		app.WithPlatformProvider(ggApp),
		app.WithEventSource(ggApp.EventSource()),
		app.WithTheme(dt.AsTheme()),
	)

	m := newMockup(dt, ggApp)
	ui.SetRoot(m.buildRoot())

	if err := desktop.Run(ggApp, ui); err != nil {
		log.Fatal(err)
	}
}
