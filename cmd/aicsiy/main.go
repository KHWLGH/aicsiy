package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	mygo.App.SetName("aicsiy")
	mygo.App.SetVersion("0.1.0")

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	var win *mygo.Window

	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if win != nil {
			win.Restore()
			win.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "aicsiy — All I Can See Is You",
			Width:             1280,
			Height:            800,
			MinWidth:          720,
			MinHeight:         480,
			StateKey:          "aicsiy-main",
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			BackgroundColor:   "#161618",
			Content: ui.View(func(c *ui.Context) {
				c.Root().Background(ui.Hex("#161618"))
				ui.Column(c).Fill().Center().Gap(8).DragWindow().Children(func() {
					ui.Text(c, "aicsiy — All I Can See Is You").FontSize(18).Bold().TextColor(ui.Hex("#F2F4F8"))
					ui.Text(c, "Initializing darkroom engine...").FontSize(13).TextColor(ui.Hex("#8E929B"))
				})
			}),
		})
	})

	_ = os.Args
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
