package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// guard keeps foreign web pages from using the API through the user's browser.
// Both checks are needed: after DNS rebinding the browser treats the foreign
// page as same-origin, and only the Host header gives it away.
func guard(host string) gin.HandlerFunc {
	crossOrigin := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		if !allowedHost(c.Request.Host, host) {
			abort(c, http.StatusForbidden,
				"host not allowed, use localhost, an IP address or the name set in HOST")
			return
		}
		if err := crossOrigin.Check(c.Request); err != nil {
			abort(c, http.StatusForbidden, "uploads from other web pages are not allowed")
		}
	}
}

// allowedHost checks a Host header against localhost and the configured HOST.
// Any IP address is fine, because DNS rebinding needs a name.
func allowedHost(header, configured string) bool {
	name := (&url.URL{Host: header}).Hostname() // without port and brackets
	if net.ParseIP(name) != nil {
		return true
	}
	name = normalizeName(name)
	return name != "" && (name == "localhost" || name == normalizeName(configured))
}

func normalizeName(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
