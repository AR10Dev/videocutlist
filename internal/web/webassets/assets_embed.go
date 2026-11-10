//go:build embed_frontend

package webassets

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed dist
var embeddedAssets embed.FS

func DefaultHandler() http.Handler {
	assets, err := fs.Sub(embeddedAssets, "dist")
	if err != nil {
		panic(err)
	}
	return HandlerFS(assets)
}
