package api

import (
	"embed"
	"net/http"
	"path"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// viewerFiles is the share viewer: a static page that decrypts a share copy
// in the browser. The key is in the link's fragment, which browsers never
// send, so no request here carries it.
//
//go:embed viewer/index.html viewer/viewer.js viewer/viewer.css
var viewerFiles embed.FS

// viewerCSP lets the page load only its own script and style, call only this
// host, and show originals from blob URLs it makes itself
const viewerCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; connect-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func viewerHeaders(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("Content-Security-Policy", viewerCSP)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
}

// viewShare serves the viewer page for a share link. It reveals nothing about
// the share: the page looks the same for any well-formed ID.
func (s *Server) viewShare(c *gin.Context) {
	if _, err := uuid.Parse(c.Param("share_id")); err != nil {
		abort(c, http.StatusNotFound, "SHARE_NOT_FOUND", "this link does not exist, has expired or has been ended", nil)
		return
	}
	page, err := viewerFiles.ReadFile("viewer/index.html")
	if err != nil {
		internalError(c, err)
		return
	}
	viewerHeaders(c)
	c.Data(http.StatusOK, "text/html; charset=utf-8", page)
}

var viewerTypes = map[string]string{"viewer.js": "text/javascript; charset=utf-8", "viewer.css": "text/css; charset=utf-8"}

// viewerAsset serves the viewer's script and style
func (s *Server) viewerAsset(c *gin.Context) {
	name := path.Base(c.Param("file"))
	ctype, ok := viewerTypes[name]
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := viewerFiles.ReadFile("viewer/" + name)
	if err != nil {
		internalError(c, err)
		return
	}
	viewerHeaders(c)
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, ctype, data)
}
