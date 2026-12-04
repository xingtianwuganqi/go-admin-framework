package integration

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework"
	"github.com/xingtianwuganqi/go-admin-framework/internal/security"
)

func TestLoginSessionHeadersAndLogout(t *testing.T) {
	f := newFixture(t, fixtureOptions{})

	resp, _ := f.get("/admin/")
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("unauthenticated dashboard: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp, body := f.get("/admin/login")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login page: %d", resp.StatusCode)
	}
	for _, header := range []string{"Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy"} {
		if resp.Header.Get(header) == "" {
			t.Fatalf("missing security header %s", header)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("unexpected CSP: %s", csp)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected no-store, got %q", resp.Header.Get("Cache-Control"))
	}
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected login CSRF cookie")
	}
	found := false
	for _, c := range cookies {
		if strings.HasSuffix(c.Name, "_login") {
			found = true
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("insecure login cookie: %#v", c)
			}
		}
	}
	if !found {
		t.Fatalf("login cookie not found: %#v", cookies)
	}
	token := csrfFromHTML(t, body)

	// Missing CSRF, missing origin, wrong password.
	form := url.Values{"username": {"editor"}, "password": {editorPassword}}
	resp, _ = f.post("/admin/login", form)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing login csrf: %d", resp.StatusCode)
	}
	form.Set("_csrf", token)
	resp, _ = f.request(http.MethodPost, "/admin/login", form, false)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing origin: %d", resp.StatusCode)
	}
	form.Set("password", "wrong-password")
	resp, body = f.post("/admin/login", form)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Invalid username or password") || strings.Contains(body, "wrong-password") {
		t.Fatalf("unexpected failure body")
	}

	// Successful login.
	resp, body = f.get("/admin/login")
	token = csrfFromHTML(t, body)
	form = url.Values{"username": {"editor"}, "password": {editorPassword}, "_csrf": {token}}
	resp, _ = f.post("/admin/login", form)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/" {
		t.Fatalf("login: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "go_admin_admin_session" {
			sessionCookie = c
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/admin" {
				t.Fatalf("bad session cookie: %#v", c)
			}
		}
	}
	if sessionCookie == nil {
		t.Fatal("session cookie missing")
	}

	resp, body = f.get("/admin/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard: %d", resp.StatusCode)
	}
	if !strings.Contains(body, "Ed Editor") || !strings.Contains(body, "Users") || !strings.Contains(body, "Read-only overview") {
		t.Fatal("dashboard content missing")
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("dashboard must not be cached")
	}

	csrf := csrfFromHTML(t, body)
	resp, _ = f.post("/admin/logout", url.Values{"_csrf": {csrf}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("logout: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = f.get("/admin/")
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("dashboard after logout: %d", resp.StatusCode)
	}

	// Replaying the old cookie must not resurrect the revoked session.
	req, _ := http.NewRequest(http.MethodGet, f.server.URL+"/admin/", nil)
	req.AddCookie(sessionCookie)
	resp2, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusSeeOther {
		t.Fatalf("revoked session accepted: %d", resp2.StatusCode)
	}
}

func TestReadAuthorizationQueryAndHTMX(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("viewer", viewerPassword)

	resp, body := f.get("/admin/r/users")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: %d", resp.StatusCode)
	}
	if strings.Contains(body, "New Users") {
		t.Fatal("viewer should not see create button")
	}
	if strings.Contains(body, "TOP-SECRET") {
		t.Fatal("unregistered secret field leaked")
	}
	if !strings.Contains(body, "gamma@example.com") {
		t.Fatal("default sort should put newest first")
	}

	resp, body = f.get("/admin/r/users?q=alpha")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "alpha@example.com") || strings.Contains(body, "gamma@example.com") {
		t.Fatalf("search failed: %d", resp.StatusCode)
	}
	resp, body = f.get("/admin/r/users?sort=age&dir=asc")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sort status: %d", resp.StatusCode)
	}
	if strings.Index(body, "beta@example.com") > strings.Index(body, "alpha@example.com") {
		t.Fatal("ascending sort not applied")
	}
	resp, body = f.get("/admin/r/users?f.status.eq=active")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "beta@example.com") {
		t.Fatalf("filter failed: %d", resp.StatusCode)
	}
	// Injection payload must be treated as a value, never SQL.
	resp, body = f.get("/admin/r/users?q=%27%20OR%201%3D1%20--")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("injection payload caused %d", resp.StatusCode)
	}
	if strings.Contains(body, "alpha@example.com") {
		t.Fatal("injection payload broadened the query")
	}
	if resp, _ := f.get("/admin/r/users?unsupported=1"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown query param: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/users?sort=secret"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown sort field: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/users?page=1&page=2"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate parameter: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/users?page=999"); resp.StatusCode != http.StatusOK {
		t.Fatalf("out-of-range page should render empty: %d", resp.StatusCode)
	}
	// Sort links reset to page 1.
	_, pageTwo := f.get("/admin/r/users?page=2")
	if !strings.Contains(pageTwo, "sort=age") || strings.Contains(pageTwo, "page=2&amp;sort=age") {
		t.Fatal("sort link should reset pagination")
	}

	resp, body = f.get("/admin/r/users/records/1")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "alpha@example.com") {
		t.Fatalf("detail: %d", resp.StatusCode)
	}
	if strings.Contains(body, "TOP-SECRET") {
		t.Fatal("detail leaked secret")
	}
	if resp, _ := f.get("/admin/r/users/records/9999"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing record: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/nope"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing resource: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/users/records/not-an-int"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("malformed id: %d", resp.StatusCode)
	}

	// HTMX fragment and Vary header.
	req, _ := http.NewRequest(http.MethodGet, f.server.URL+"/admin/r/users", nil)
	req.Header.Set("HX-Request", "true")
	htmxResp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	htmxBody := readBody(t, htmxResp)
	if htmxResp.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(htmxBody), "<html") {
		t.Fatalf("HTMX fragment invalid: %d", htmxResp.StatusCode)
	}
	if !strings.Contains(htmxBody, `id="admin-content"`) {
		t.Fatal("fragment missing admin-content")
	}
	if !strings.Contains(htmxResp.Header.Get("Vary"), "HX-Request") {
		t.Fatal("missing Vary: HX-Request")
	}

	// Read-only role cannot mutate even by direct request.
	csrf := csrfFromHTML(t, body)
	before := f.countUsers()
	resp, _ = f.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {"intruder@example.com"}, "status": {"active"},
		"age": {"1"}, "active": {"true"}, "created_at": {"2026-01-01T00:00"},
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer create: %d", resp.StatusCode)
	}
	if f.countUsers() != before {
		t.Fatal("viewer mutation changed data")
	}
	if resp, _ := f.post("/admin/r/users/records/1/delete", url.Values{"_csrf": {csrf}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer delete: %d", resp.StatusCode)
	}
}

var versionRe = regexp.MustCompile(`name="_version" value="([^"]*)"`)

func TestDisabledOperationsAreForbidden(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("editor", editorPassword)
	csrf := f.csrf()
	resp, _ := f.get("/admin/r/archived-users")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list-only resource list: %d", resp.StatusCode)
	}
	// The policy grants these permissions, but the resource did not enable them.
	if resp, _ := f.post("/admin/r/archived-users", url.Values{"_csrf": {csrf}, "email": {"x@example.com"}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled create: %d", resp.StatusCode)
	}
	if resp, _ := f.post("/admin/r/archived-users/records/1", url.Values{"_csrf": {csrf}, "email": {"x@example.com"}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled update: %d", resp.StatusCode)
	}
	if resp, _ := f.post("/admin/r/archived-users/records/1/delete", url.Values{"_csrf": {csrf}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disabled delete: %d", resp.StatusCode)
	}
}

func TestWriteFlowValidationVersionAndSoftDelete(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("editor", editorPassword)
	csrf := f.csrf()

	resp, body := f.get("/admin/r/users/new")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `name="email"`) {
		t.Fatalf("new form: %d", resp.StatusCode)
	}

	// Required field validation.
	resp, body = f.post("/admin/r/users", url.Values{"_csrf": {csrf}, "status": {"active"}})
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "This field is required.") {
		t.Fatalf("required validation: %d", resp.StatusCode)
	}
	// Mass assignment rejection.
	resp, _ = f.post("/admin/r/users", url.Values{"_csrf": {csrf}, "email": {"x@y.com"}, "secret": {"owned"}})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", resp.StatusCode)
	}
	// Required CSRF after authentication.
	req := url.Values{"email": {"nocsrf@example.com"}, "status": {"active"}}
	resp, _ = f.post("/admin/r/users", req)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf: %d", resp.StatusCode)
	}
	// Duplicate fields and wrong media type.
	resp, _ = f.post("/admin/r/users", url.Values{"_csrf": {csrf}, "email": {"a@example.com", "b@example.com"}, "status": {"active"}})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate field: %d", resp.StatusCode)
	}
	rawReq, _ := http.NewRequest(http.MethodPost, f.server.URL+"/admin/r/users", strings.NewReader("x=1"))
	rawReq.Header.Set("Content-Type", "text/plain")
	rawReq.Header.Set("Origin", f.origin)
	rawResp, err := f.client.Do(rawReq)
	if err != nil {
		t.Fatal(err)
	}
	rawResp.Body.Close()
	if rawResp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("media type: %d", rawResp.StatusCode)
	}
	// Oversized body is rejected before parsing.
	resp, _ = f.post("/admin/r/users", url.Values{"_csrf": {csrf}, "email": {strings.Repeat("x", 70<<10)}})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body: %d", resp.StatusCode)
	}

	// Create with explicit zero/false values.
	resp, _ = f.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {"delta@example.com"}, "status": {"active"},
		"age": {"0"}, "active": {"false"}, "created_at": {"2026-02-01T10:00"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create: %d", resp.StatusCode)
	}
	location := resp.Header.Get("Location")
	if !strings.HasPrefix(location, "/admin/r/users/records/") {
		t.Fatalf("create location: %q", location)
	}
	var created user
	if err := f.db.Where("email = ?", "delta@example.com").First(&created).Error; err != nil {
		t.Fatal(err)
	}
	if created.Age != 0 || created.Active {
		t.Fatal("zero/false values were not preserved")
	}
	if created.Version != 0 {
		t.Fatalf("expected initial version 0, got %d", created.Version)
	}
	detailPath := strings.Split(location, "?")[0]
	resp, body = f.get(location)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Record created.") {
		t.Fatalf("flash/detail: %d", resp.StatusCode)
	}

	// Duplicate email.
	resp, _ = f.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {"delta@example.com"}, "status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}

	// Edit form + version.
	resp, body = f.get(detailPath + "/edit")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit: %d", resp.StatusCode)
	}
	vm := versionRe.FindStringSubmatch(body)
	if len(vm) != 2 {
		t.Fatal("version field missing")
	}
	version := vm[1]
	resp, _ = f.post(detailPath, url.Values{
		"_csrf": {csrf}, "_version": {version}, "email": {"delta@example.com"},
		"status": {"disabled"}, "age": {"0"}, "active": {"false"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("update: %d", resp.StatusCode)
	}
	if err := f.db.First(&created, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if created.Status != "disabled" || created.Age != 0 || created.Active || created.Version != 1 {
		t.Fatalf("unexpected stored update: %#v", created)
	}

	// Stale version conflict, values preserved in the form.
	resp, body = f.post(detailPath, url.Values{
		"_csrf": {csrf}, "_version": {version}, "email": {"delta@example.com"},
		"status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(body, "changed while") {
		t.Fatalf("stale update: %d", resp.StatusCode)
	}
	if !strings.Contains(body, "disabled") {
		t.Fatal("submitted values not preserved in conflict form")
	}

	// Delete requires CSRF and is soft only.
	if resp, _ := f.post(detailPath+"/delete", url.Values{"_version": {version}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("delete without csrf: %d", resp.StatusCode)
	}
	resp, _ = f.post(detailPath+"/delete", url.Values{"_csrf": {csrf}, "_version": {"1"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp, _ := f.get(detailPath); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted detail: %d", resp.StatusCode)
	}
	var unscoped int64
	if err := f.db.Unscoped().Model(&user{}).Where("email = ?", "delta@example.com").Count(&unscoped).Error; err != nil {
		t.Fatal(err)
	}
	if unscoped != 1 {
		t.Fatalf("hard delete suspected, count=%d", unscoped)
	}
}

func TestNullableFieldRoundTrip(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("editor", editorPassword)
	csrf := f.csrf()
	resp, _ := f.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "_null.note": {"1"}, "email": {"nullable@example.com"},
		"status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create nullable: %d", resp.StatusCode)
	}
	var row user
	if err := f.db.Where("email = ?", "nullable@example.com").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Note != nil {
		t.Fatalf("expected NULL, got %q", *row.Note)
	}
	detail := strings.Split(resp.Header.Get("Location"), "?")[0]
	resp, body := f.get(detail + "/edit")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "name=\"_null.note\"") {
		t.Fatalf("edit nullable: %d", resp.StatusCode)
	}
	vm := versionRe.FindStringSubmatch(body)
	if len(vm) != 2 {
		t.Fatal("version missing")
	}
	resp, _ = f.post(detail, url.Values{
		"_csrf": {csrf}, "_version": {vm[1]}, "email": {"nullable@example.com"},
		"status": {"active"}, "active": {"true"}, "note": {"hello"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("set nullable: %d", resp.StatusCode)
	}
	if err := f.db.First(&row, row.ID).Error; err != nil || row.Note == nil || *row.Note != "hello" {
		t.Fatalf("note not set: %#v %v", row.Note, err)
	}
	resp, body = f.get(detail + "/edit")
	vm = versionRe.FindStringSubmatch(body)
	if len(vm) != 2 {
		t.Fatal("version missing after update")
	}
	resp, _ = f.post(detail, url.Values{
		"_csrf": {csrf}, "_version": {vm[1]}, "email": {"nullable@example.com"},
		"status": {"active"}, "active": {"true"}, "_null.note": {"1"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("clear nullable: %d", resp.StatusCode)
	}
	if err := f.db.First(&row, row.ID).Error; err != nil || row.Note != nil {
		t.Fatalf("note not cleared: %#v %v", row.Note, err)
	}
}

func TestXSSIsEscaped(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("editor", editorPassword)
	csrf := f.csrf()
	payload := `<script>alert("x")</script>`
	resp, _ := f.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {payload + "@example.com"}, "status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("create xss payload: %d", resp.StatusCode)
	}
	loc := strings.Split(resp.Header.Get("Location"), "?")[0]
	resp, body := f.get(loc)
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	if strings.Contains(body, payload) || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatal("stored value was not HTML-escaped")
	}
}

func TestActionsAuthorizationIdempotencyAndAudit(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	f.login("viewer", viewerPassword)
	if resp, _ := f.get("/admin/r/users/records/1/actions/reset-age"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer action GET: %d", resp.StatusCode)
	}

	f2 := newFixture(t, fixtureOptions{})
	f2.login("editor", editorPassword)
	csrf := f2.csrf()
	resp, body := f2.get("/admin/r/users/records/1")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "Reset age") {
		t.Fatalf("action not listed: %d", resp.StatusCode)
	}
	resp, body = f2.get("/admin/r/users/records/1/actions/reset-age")
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "host service") {
		t.Fatalf("action page: %d", resp.StatusCode)
	}
	intent := intentFromHTML(t, body)
	// Missing reason -> 422 and no handler call.
	resp, _ = f2.post("/admin/r/users/records/1/actions/reset-age", url.Values{"_csrf": {csrf}, "_intent": {intent}, "reason": {""}})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("action validation: %d", resp.StatusCode)
	}
	if f2.action.count() != 0 {
		t.Fatal("handler called on validation failure")
	}
	// Fresh confirmation.
	resp, body = f2.get("/admin/r/users/records/1/actions/reset-age")
	intent = intentFromHTML(t, body)
	resp, _ = f2.post("/admin/r/users/records/1/actions/reset-age", url.Values{
		"_csrf": {csrf}, "_intent": {intent}, "reason": {"synthetic support reason"},
	})
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("action post: %d", resp.StatusCode)
	}
	if f2.action.count() != 1 {
		t.Fatalf("handler count=%d", f2.action.count())
	}
	if f2.action.last.IdempotencyKey == "" || f2.action.last.RecordID != "1" || f2.action.last.Actor.ID != "editor-1" {
		t.Fatalf("unexpected action input: %#v", f2.action.last)
	}
	if reason, _ := f2.action.last.Values["reason"].(string); reason != "synthetic support reason" {
		t.Fatalf("reason not passed: %v", f2.action.last.Values)
	}
	// Replay the same intent token.
	resp, _ = f2.post("/admin/r/users/records/1/actions/reset-age", url.Values{
		"_csrf": {csrf}, "_intent": {intent}, "reason": {"replay"},
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("replay: %d", resp.StatusCode)
	}
	if f2.action.count() != 1 {
		t.Fatal("replayed action executed twice")
	}
	// Token is bound to the record.
	resp, body = f2.get("/admin/r/users/records/2/actions/reset-age")
	intent2 := intentFromHTML(t, body)
	resp, _ = f2.post("/admin/r/users/records/1/actions/reset-age", url.Values{
		"_csrf": {csrf}, "_intent": {intent2}, "reason": {"wrong record"},
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-record token: %d", resp.StatusCode)
	}
	if f2.action.count() != 1 {
		t.Fatal("cross-record token executed")
	}

	events := f2.audit.Events()
	success := false
	for _, e := range events {
		if e.Operation == admin.OpAction && e.Action == "reset-age" && e.Outcome == "success" {
			success = true
			if !strings.Contains(e.Reason, "synthetic") {
				t.Fatalf("audit reason missing: %#v", e)
			}
		}
		if e.Operation == admin.OpAction && strings.Contains(strings.Join(e.ChangedFields, ","), "synthetic") {
			t.Fatal("audit recorded field values")
		}
	}
	if !success {
		t.Fatal("action success audit missing")
	}
}

var intentRe = regexp.MustCompile(`name="_intent" value="([^"]+)"`)

func intentFromHTML(t *testing.T, body string) string {
	t.Helper()
	m := intentRe.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatal("intent token missing")
	}
	return m[1]
}

func TestSessionExpiryAndAuditFailClosed(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	token, err := security.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	err = f.sessions.Create(t.Context(), security.HashToken(token), admin.Session{
		UserID: "viewer-1", CSRFToken: "csrf", CreatedAt: now.Add(-3 * time.Hour),
		LastSeenAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, f.server.URL+"/admin/", nil)
	req.AddCookie(&http.Cookie{Name: "go_admin_admin_session", Value: token})
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("idle-expired session accepted: %d", resp.StatusCode)
	}
	if f.sessions.Len() != 0 {
		t.Fatal("expired session was not revoked")
	}
	// Audit intent failure must fail closed before a mutation.
	f2 := newFixture(t, fixtureOptions{failAudit: true})
	f2.login("editor", editorPassword)
	csrf := f2.csrf()
	before := f2.countUsers()
	resp, _ = f2.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {"auditfail@example.com"}, "status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("audit failure status: %d", resp.StatusCode)
	}
	if f2.countUsers() != before {
		t.Fatal("mutation executed despite failed audit intent")
	}

	// Outcome failure after the mutation must not retry and must warn.
	f3 := newFixture(t, fixtureOptions{failOutcome: true})
	f3.login("editor", editorPassword)
	csrf = f3.csrf()
	before = f3.countUsers()
	resp, body := f3.post("/admin/r/users", url.Values{
		"_csrf": {csrf}, "email": {"outcomefail@example.com"}, "status": {"active"}, "active": {"true"},
	})
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(body, "may have completed") {
		t.Fatalf("outcome failure: %d", resp.StatusCode)
	}
	if f3.countUsers() != before+1 {
		t.Fatal("mutation should have committed before outcome audit failure")
	}
}

func TestAssetsPathTraversalAndMethods(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	tests := []struct {
		path        string
		contentType string
	}{
		{"/admin/assets/app.css", "text/css"},
		{"/admin/assets/admin.js", "text/javascript"},
		{"/admin/assets/htmx.min.js", "text/javascript"},
	}
	for _, tc := range tests {
		resp, body := f.get(tc.path)
		if resp.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("%s: %d", tc.path, resp.StatusCode)
		}
		if !strings.Contains(resp.Header.Get("Content-Type"), tc.contentType) {
			t.Fatalf("%s content type: %s", tc.path, resp.Header.Get("Content-Type"))
		}
		if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s cache/nosniff headers missing", tc.path)
		}
	}
	if resp, _ := f.get("/admin/assets/missing.css"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/assets/"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("directory listing: %d", resp.StatusCode)
	}
	if resp, _ := f.post("/admin/assets/app.css", url.Values{}); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("asset POST: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/admin/r/users/records/%2Fetc%2Fpasswd"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("encoded slash: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPut, f.server.URL+"/admin/r/users", nil)
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(resp.Header.Get("Allow"), "GET") {
		t.Fatalf("method not allowed: %d %q", resp.StatusCode, resp.Header.Get("Allow"))
	}
	f.login("editor", editorPassword)
	if resp, _ := f.get("/admin/r/users/records/1/actions/nope"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown action: %d", resp.StatusCode)
	}
}

func (f *fixture) countUsers() int64 {
	var n int64
	if err := f.db.Unscoped().Model(&user{}).Count(&n).Error; err != nil {
		f.t.Fatal(err)
	}
	return n
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLoginRateLimit(t *testing.T) {
	f := newFixture(t, fixtureOptions{})
	for i := 0; i < 5; i++ {
		_, body := f.get("/admin/login")
		token := csrfFromHTML(t, body)
		resp, _ := f.post("/admin/login", url.Values{
			"username": {"editor"}, "password": {"wrong-password"}, "_csrf": {token},
		})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	_, body := f.get("/admin/login")
	token := csrfFromHTML(t, body)
	resp, _ := f.post("/admin/login", url.Values{
		"username": {"editor"}, "password": {editorPassword}, "_csrf": {token},
	})
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limit: %d", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
}
