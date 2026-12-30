package api

import (
	_ "embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

var (
	//go:embed web/index.html
	indexHTML []byte
	//go:embed web/app.js
	appJS []byte
	//go:embed web/style.css
	styleCSS []byte
)

// pagePolicy allows only the program's own files, no inline code and no frame
// around the page.
const pagePolicy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func addPage(r *gin.Engine) {
	r.GET("/", pageFile("text/html; charset=utf-8", indexHTML))
	r.GET("/app.js", pageFile("text/javascript; charset=utf-8", appJS))
	r.GET("/style.css", pageFile("text/css; charset=utf-8", styleCSS))
}

// pageFile serves one embedded file. The content type is fixed, because Go's
// lookup by file extension uses the registry on Windows and can be wrong.
func pageFile(contentType string, content []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Content-Security-Policy", pagePolicy)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, contentType, content)
	}
}
