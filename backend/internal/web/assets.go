package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist fallback/index.html
var assets embed.FS

func FrontendFS() (fs.FS, error) {
	if _, err := fs.Stat(assets, "dist/index.html"); err == nil {
		frontendFS, subErr := fs.Sub(assets, "dist")
		if subErr != nil {
			return nil, subErr
		}
		return frontendFS, nil
	}

	fallbackFS, err := fs.Sub(assets, "fallback")
	if err != nil {
		return nil, err
	}

	return fallbackFS, nil
}
