// Package ginadapter mounts an admin handler on a Gin engine without changing
// the host's middleware or routes.
package ginadapter

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/xingtianwuganqi/go-admin-framework"
)

// Mount registers the admin handler at its configured base path and all
// methods are forwarded so the core can return 405 where appropriate. The
// complete request path (including the base path) is passed to the core
// handler; no StripPrefix is applied.
func Mount(r *gin.Engine, a *admin.Admin) (err error) {
	if r == nil {
		return fmt.Errorf("ginadapter: engine is required")
	}
	if a == nil {
		return fmt.Errorf("ginadapter: admin instance is required")
	}
	handler, err := a.Handler()
	if err != nil {
		return err
	}
	base := a.Config().BasePath
	wildcard := base + "/*path"
	for _, route := range r.Routes() {
		if route.Path == base || route.Path == wildcard {
			return fmt.Errorf("ginadapter: route %q is already registered", route.Path)
		}
		if strings.HasPrefix(route.Path, base+"/") && route.Path != wildcard {
			return fmt.Errorf("ginadapter: existing route %q conflicts with admin wildcard mount", route.Path)
		}
	}
	h := gin.WrapH(handler)
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("ginadapter: mount %q failed: %v", base, recovered)
		}
	}()
	r.Any(base, h)
	r.Any(wildcard, h)
	return nil
}
