package main

import "embed"

//go:embed ui.html ui.css ui.js
var assets embed.FS

func readAsset(name string) ([]byte, error) {
	return assets.ReadFile(name)
}
