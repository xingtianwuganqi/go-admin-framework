// Package core contains the stable public contracts of the admin framework.
// The root package re-exports these types so applications normally import only
// the root "admin" package.
package core

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Config controls the behaviour of an Admin instance.
type Config struct {
	Title        string
	BasePath     string // absolute path, no trailing slash, e.g. /admin
	PublicOrigin string // canonical origin, e.g. https://example.com

	CookieName   string
	SecureCookie bool

	SessionIdle     time.Duration
	SessionAbsolute time.Duration

	DefaultPageSize int
	MaxPageSize     int

	QueryTimeout time.Duration
	MaxBodyBytes int64

	// Login rate limiting. A zero value selects a secure default.
	LoginAttemptsPerAccount int
	LoginAttemptsPerIP      int
	LoginRateWindow         time.Duration

	// Development permits plain HTTP only on loopback hosts.
	Development bool
}

const (
	defaultTitle           = "Admin"
	defaultSessionIdle     = 30 * time.Minute
	defaultSessionAbsolute = 8 * time.Hour
	defaultPageSize        = 20
	defaultMaxPageSize     = 100
	defaultQueryTimeout    = 10 * time.Second
	defaultMaxBodyBytes    = 64 << 10
	defaultLoginPerAccount = 5
	defaultLoginPerIP      = 20
	defaultLoginRateWindow = time.Minute
	minSessionIdle         = time.Minute
	maxSessionIdle         = 24 * time.Hour
	minSessionAbsolute     = time.Minute
	maxSessionAbsolute     = 30 * 24 * time.Hour
	maxBasePathLen         = 128
	maxQueryTimeout        = 60 * time.Second
	minMaxBodyBytes        = 1 << 10
	maxMaxBodyBytes        = 1 << 20
	maxPageSizeLimit       = 1000
	pageLimit              = 10000
)

var (
	basePathPattern = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
	cookiePattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Normalize validates the configuration, applies defaults and returns the
// effective configuration. It never mutates receiver state.
func (c Config) Normalize() (Config, error) {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		c.Title = defaultTitle
	}
	if len(c.Title) > 120 {
		return c, fmt.Errorf("config: title must be at most 120 characters")
	}

	c.BasePath = strings.TrimSpace(c.BasePath)
	if c.BasePath == "" {
		return c, fmt.Errorf("config: base path is required")
	}
	if len(c.BasePath) > maxBasePathLen {
		return c, fmt.Errorf("config: base path is too long")
	}
	if !basePathPattern.MatchString(c.BasePath) {
		return c, fmt.Errorf("config: base path must be an absolute path such as /admin without a trailing slash")
	}
	if strings.HasSuffix(c.BasePath, "/") {
		return c, fmt.Errorf("config: base path must not end with a slash")
	}

	origin, err := normalizeOrigin(c.PublicOrigin)
	if err != nil {
		return c, err
	}
	c.PublicOrigin = origin

	isHTTPS := strings.HasPrefix(origin, "https://")
	if !isHTTPS && !c.Development {
		return c, fmt.Errorf("config: public origin must use https outside development mode")
	}
	if !isHTTPS && c.Development {
		u, _ := url.Parse(origin)
		host := u.Hostname()
		if !isLoopbackHost(host) {
			return c, fmt.Errorf("config: development mode only permits plain HTTP on loopback hosts")
		}
	}
	if isHTTPS {
		c.SecureCookie = true
	} else {
		c.SecureCookie = false
	}

	c.CookieName = strings.TrimSpace(c.CookieName)
	if c.CookieName == "" {
		c.CookieName = defaultCookieName(c.BasePath)
	}
	if !cookiePattern.MatchString(c.CookieName) {
		return c, fmt.Errorf("config: cookie name must contain only letters, digits, underscore or hyphen")
	}

	if c.SessionIdle == 0 {
		c.SessionIdle = defaultSessionIdle
	}
	if c.SessionAbsolute == 0 {
		c.SessionAbsolute = defaultSessionAbsolute
	}
	if c.SessionIdle < minSessionIdle || c.SessionIdle > maxSessionIdle {
		return c, fmt.Errorf("config: session idle must be between %s and %s", minSessionIdle, maxSessionIdle)
	}
	if c.SessionAbsolute < minSessionAbsolute || c.SessionAbsolute > maxSessionAbsolute {
		return c, fmt.Errorf("config: session absolute lifetime must be between %s and %s", minSessionAbsolute, maxSessionAbsolute)
	}
	if c.SessionAbsolute < c.SessionIdle {
		return c, fmt.Errorf("config: session absolute lifetime must not be shorter than idle lifetime")
	}

	if c.DefaultPageSize == 0 {
		c.DefaultPageSize = defaultPageSize
	}
	if c.MaxPageSize == 0 {
		c.MaxPageSize = defaultMaxPageSize
	}
	if c.DefaultPageSize < 1 || c.DefaultPageSize > maxPageSizeLimit {
		return c, fmt.Errorf("config: default page size must be between 1 and %d", maxPageSizeLimit)
	}
	if c.MaxPageSize < 1 || c.MaxPageSize > maxPageSizeLimit {
		return c, fmt.Errorf("config: max page size must be between 1 and %d", maxPageSizeLimit)
	}
	if c.DefaultPageSize > c.MaxPageSize {
		return c, fmt.Errorf("config: default page size must not exceed max page size")
	}

	if c.QueryTimeout == 0 {
		c.QueryTimeout = defaultQueryTimeout
	}
	if c.QueryTimeout < time.Second || c.QueryTimeout > maxQueryTimeout {
		return c, fmt.Errorf("config: query timeout must be between 1s and %s", maxQueryTimeout)
	}

	if c.MaxBodyBytes == 0 {
		c.MaxBodyBytes = defaultMaxBodyBytes
	}
	if c.MaxBodyBytes < minMaxBodyBytes || c.MaxBodyBytes > maxMaxBodyBytes {
		return c, fmt.Errorf("config: max body size must be between %d and %d bytes", minMaxBodyBytes, maxMaxBodyBytes)
	}

	if c.LoginAttemptsPerAccount == 0 {
		c.LoginAttemptsPerAccount = defaultLoginPerAccount
	}
	if c.LoginAttemptsPerIP == 0 {
		c.LoginAttemptsPerIP = defaultLoginPerIP
	}
	if c.LoginAttemptsPerAccount < 1 || c.LoginAttemptsPerIP < 1 {
		return c, fmt.Errorf("config: login rate limits must be positive")
	}
	if c.LoginRateWindow == 0 {
		c.LoginRateWindow = defaultLoginRateWindow
	}
	if c.LoginRateWindow < time.Second || c.LoginRateWindow > time.Hour {
		return c, fmt.Errorf("config: login rate window must be between 1s and 1h")
	}

	return c, nil
}

// BasePathSegments returns the non-empty segments of the configured base path.
func (c Config) BasePathSegments() []string {
	return strings.Split(strings.TrimPrefix(c.BasePath, "/"), "/")
}

// PageLimit is the maximum accepted page number.
func PageLimit() int { return pageLimit }

func normalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("config: public origin is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("config: public origin must be an absolute URL such as https://example.com")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", fmt.Errorf("config: public origin must use http or https")
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("config: public origin must not contain credentials, path, query or fragment")
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("config: invalid public origin host")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("config: invalid public origin host")
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if port != "" && !((u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80")) {
		host += ":" + port
	}
	return strings.ToLower(u.Scheme) + "://" + host, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func defaultCookieName(basePath string) string {
	name := strings.Trim(basePath, "/")
	name = strings.NewReplacer("/", "_", ".", "_").Replace(name)
	if name == "" {
		name = "admin"
	}
	return "go_admin_" + name + "_session"
}
