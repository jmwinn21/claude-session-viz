//go:build desktop

package main

import (
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"csviz/internal/model"
	"csviz/internal/web"
)

func runApp(m *model.Model) error {
	return wails.Run(&options.App{
		Title:       "csviz",
		Width:       1400,
		Height:      900,
		AssetServer: &assetserver.Options{Handler: web.Handler(m)},
	})
}
