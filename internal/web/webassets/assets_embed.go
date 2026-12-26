//go:build embed_frontend

package webassets

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist
var embeddedAssets embed.FS

func Embedded() fs.FS {
	assets, err := fs.Sub(embeddedAssets, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}

func DefaultHandler() http.Handler {
	return HandlerFS(Embedded())
}
