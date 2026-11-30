package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/app"
	"github.com/Licoy/huncrow/internal/fonts"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func main() {
	if err := fonts.Register(); err != nil {
		log.Fatal(err)
	}
	wb := app.New()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:                locales.AppName(),
			Width:                1280,
			Height:               800,
			MinWidth:             720,
			MinHeight:            480,
			StateKey:             "main",
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: int(theme.Space14), Y: int(theme.Space14)},
			BackgroundColor:      theme.WindowBackground(),
			Content:              ui.View(wb.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
