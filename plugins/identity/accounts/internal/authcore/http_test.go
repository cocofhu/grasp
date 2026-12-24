package auth_test

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	identity "github.com/cocofhu/grasp/plugins/identity/accounts"
	identityapi "github.com/cocofhu/grasp/plugins/identity/accounts/api"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	authhttp "github.com/cocofhu/grasp/plugins/identity/accounts/httpapi"
	auth "github.com/cocofhu/grasp/plugins/identity/accounts/internal/authcore"
	"github.com/cocofhu/grasp/plugins/identity/accounts/internal/store"
	"github.com/cocofhu/grasp/plugins/identity/settings"
)

type testedAuthHTTP struct {
	*auth.Service
	*authhttp.HTTP
	cfg *settings.Config
}

func setupAuthHTTP(t *testing.T, admins ...bool) (*testedAuthHTTP, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/auth.db")
	if err != nil {
		t.Fatal(err)
	}

	authtest.SeedAccount(t, db, "admin", "secret", len(admins) > 0 && admins[0])
	cfg := &settings.Config{}
	current := func() *settings.Config { return cfg }
	svc := &testedAuthHTTP{
		cfg:     cfg,
		Service: auth.NewService(db, current),
		HTTP:    authhttp.NewHTTP(identity.NewAuth(db, current).Ports),
	}

	r := gin.New()
	r.POST("/login", svc.LoginHandler)
	r.POST("/logout", svc.LogoutHandler)
	r.GET("/me", svc.MeHandler)
	r.GET("/api/protected", svc.APIMiddleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/sandbox/*path", svc.SandboxRedirectMiddleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"sandbox": true})
	})
	r.GET("/ws", func(c *gin.Context) {
		if _, ok := svc.RequireSession(c); ok {
			c.JSON(http.StatusOK, gin.H{"ws": true})
		}
	})
	return svc, r
}

func TestLoginHandlerSuccess(t *testing.T) {
	_, r := setupAuthHTTP(t)
	body, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "secret",
		"redirect": "/projects",
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["username"] != "admin" || resp["redirect"] != "/projects" {
		t.Fatalf("response: %+v", resp)
	}
	cookies := w.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == authhttp.CookieName && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected session cookie")
	}
}

func TestLoginHandlerReportsAdminRole(t *testing.T) {
	for _, admin := range []bool{true, false} {
		svc, r := setupAuthHTTP(t, admin)

		body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret"})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("login: %d %s", w.Code, w.Body.String())
		}
		var login map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &login); err != nil {
			t.Fatal(err)
		}
		if login["is_admin"] != admin {
			t.Fatalf("admin=%v: login is_admin = %v", admin, login["is_admin"])
		}

		var token string
		for _, c := range w.Result().Cookies() {
			if c.Name == authhttp.CookieName {
				token = c.Value
			}
		}
		sess, err := svc.ValidateSession(t.Context(), token)
		if err != nil {
			t.Fatal(err)
		}
		mw := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(mw)
		c.Request = httptest.NewRequest(http.MethodGet, "/me", nil)
		c.Set("auth_session", fixtureSession(sess))
		svc.MeHandler(c)
		var me authhttp.MeResponse
		if err := json.Unmarshal(mw.Body.Bytes(), &me); err != nil {
			t.Fatal(err)
		}
		if me.IsAdmin != admin {
			t.Fatalf("admin=%v: /me is_admin = %v", admin, me.IsAdmin)
		}
	}
}

func TestLoginCookieFollowsSessionTTL(t *testing.T) {
	for _, tc := range []struct {
		ttl    string
		maxAge int
	}{
		{"720h", 30 * 24 * 3600},
		{"168h", 7 * 24 * 3600},
		{"2h", 2 * 3600},
		{"", 7 * 24 * 3600},
	} {
		t.Run(tc.ttl, func(t *testing.T) {
			svc, r := setupAuthHTTP(t)
			svc.cfg.Auth.SessionTTL = tc.ttl

			body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret"})
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusOK {
				t.Fatalf("login: %d %s", w.Code, w.Body.String())
			}
			var resp struct {
				ExpiresAt time.Time `json:"expires_at"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			var cookie *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == authhttp.CookieName {
					cookie = c
				}
			}
			if cookie == nil {
				t.Fatal("expected session cookie")
			}
			if d := cookie.MaxAge - tc.maxAge; d < -1 || d > 1 {
				t.Fatalf("cookie Max-Age = %d, want ~%d", cookie.MaxAge, tc.maxAge)
			}
			if d := time.Until(resp.ExpiresAt) - time.Duration(cookie.MaxAge)*time.Second; d < -2*time.Second || d > 2*time.Second {
				t.Fatalf("cookie Max-Age %d does not match expires_at %s", cookie.MaxAge, resp.ExpiresAt)
			}
		})
	}
}

func TestSessionCookieMaxAgeNeverDeletes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	authhttp.SetSessionCookie(c, "late", time.Now().Add(-time.Second))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != "late" || cookies[0].MaxAge != 1 {
		t.Fatalf("cookies: %+v", cookies)
	}
}

func TestSessionBrowserOriginCompatibility(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	session, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, target, origin, site string
		want                       int
	}{
		{"native client", "", "", "", http.StatusOK},
		{"same origin", "", "http://grasp.test:8080", "", http.StatusOK},
		{"dev proxy", "", "http://grasp.test:5173", "same-origin", http.StatusOK},
		{"tls proxy without forwarded proto", "http://grasp.test/api/protected", "https://grasp.test", "", http.StatusOK},
		{"explicit default port", "http://grasp.test:443/api/protected", "https://grasp.test", "", http.StatusOK},
		{"ipv6 host", "http://[::1]:8080/api/protected", "http://[::1]:8080", "", http.StatusOK},
		{"different port", "", "http://grasp.test:9090", "", http.StatusForbidden},
		{"preview port behind default port", "http://grasp.test/api/protected", "http://grasp.test:9090", "", http.StatusForbidden},
		{"non-http origin", "", "file://grasp.test:8080", "", http.StatusForbidden},
		{"opaque preview", "", "null", "", http.StatusForbidden},
		{"cross origin metadata", "", "", "same-site", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = "http://grasp.test:8080/api/protected"
			}
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: session.Token})
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestSessionIgnoresPlantedCookies(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	victim, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string, tokens ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, token := range tokens {
			req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: token})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := request("/api/protected", "planted-invalid", victim.Token); w.Code != http.StatusOK {
		t.Fatalf("an invalid planted cookie hid the real session: %d", w.Code)
	}
	if w := request("/api/protected", victim.Token, victim.Token); w.Code != http.StatusOK {
		t.Fatalf("a repeated cookie value was treated as two sessions: %d", w.Code)
	}

	w := request("/api/protected", other.Token, victim.Token)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("two valid sessions must not authenticate: %d", w.Code)
	}
	cleared := map[string]bool{}
	for _, ck := range w.Result().Cookies() {
		if ck.Name == authhttp.CookieName && ck.MaxAge < 0 {
			cleared[ck.Path+"|"+ck.Domain] = true
		}
	}
	for _, key := range []string{"/|", "/api|", "/api/|", "/api/protected|", "/api|example.com"} {
		if !cleared[key] {
			t.Errorf("cookie copy %q was not expired: %v", key, cleared)
		}
	}

	if w := request("/sandbox/1/", other.Token, victim.Token); w.Code != http.StatusFound {
		t.Fatalf("sandbox proxy accepted two sessions: %d", w.Code)
	}
	if w := request("/ws", other.Token, victim.Token); w.Code != http.StatusUnauthorized {
		t.Fatalf("websocket accepted two sessions: %d", w.Code)
	}
}

func TestLogoutDeletesEverySessionCookie(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	first, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Login(t.Context(), "admin", "secret")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: first.Token})
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: second.Token})
	r.ServeHTTP(httptest.NewRecorder(), req)
	for _, id := range []string{first.Token, second.Token} {
		if _, err := svc.ValidateSession(t.Context(), id); err == nil {
			t.Fatal("logout left a session alive")
		}
	}
}

func TestLoginHandlerInvalidJSON(t *testing.T) {
	_, r := setupAuthHTTP(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader([]byte("not-json")))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid json: %d", w.Code)
	}
}

func TestLoginHandlerWrongPassword(t *testing.T) {
	_, r := setupAuthHTTP(t)
	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "wrong"})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
}

func TestLoginHandlerSeparatesClientsOfTrustedProxy(t *testing.T) {
	for _, tt := range []struct {
		name    string
		proxies []string
		want    int
	}{
		{name: "trusted proxy", proxies: []string{"192.0.2.10/32"}, want: http.StatusOK},
		{name: "untrusted proxy", want: http.StatusTooManyRequests},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, r := setupAuthHTTP(t)
			if err := r.SetTrustedProxies(tt.proxies); err != nil {
				t.Fatal(err)
			}
			login := func(username, password, forwardedIP string) int {
				body, _ := json.Marshal(map[string]string{"username": username, "password": password})
				req := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
				req.RemoteAddr = "192.0.2.10:1234"
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Forwarded-For", forwardedIP)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				return w.Code
			}
			for attempt := range 5 {
				if got := login(" ADMIN ", "wrong", "198.51.100.20"); got != http.StatusUnauthorized {
					t.Fatalf("attempt %d: got status %d", attempt+1, got)
				}
			}
			if got := login("admin", "wrong", "198.51.100.20"); got != http.StatusTooManyRequests {
				t.Fatalf("same client after reaching the quota: got status %d", got)
			}
			if got := login("admin", "secret", "198.51.100.21"); got != tt.want {
				t.Fatalf("same account with a different forwarded IP: got status %d, want %d", got, tt.want)
			}
		})
	}
}

func TestLogoutAndMeHandler(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	sess, err := svc.CreateSession("admin")
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: sess.Token})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("me without middleware: %d", w.Code)
	}

	// MeHandler with session in context (simulating middleware).
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/me", nil)
	c.Set("auth_session", fixtureSession(sess.Session))
	svc.MeHandler(c)
	if c.Writer.Status() != http.StatusOK {
		t.Fatalf("me with session: %d", c.Writer.Status())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: sess.Token})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("logout: %d", w.Code)
	}
}

func TestAPIMiddleware(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	sess, err := svc.CreateSession("admin")
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauth: %d", w.Code)
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: sess.Token})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("auth: %d %s", w.Code, w.Body.String())
	}
}

func TestSandboxRedirectMiddleware(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sandbox/1/", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("redirect: %d", w.Code)
	}
	if loc := w.Header().Get("Location"); loc == "" || loc == "/login" {
		t.Fatalf("location: %q", loc)
	}

	sess, _ := svc.CreateSession("admin")
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/sandbox/1/", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: sess.Token})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("authed sandbox: %d", w.Code)
	}
}

func TestRequireSession(t *testing.T) {
	svc, r := setupAuthHTTP(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("require session: %d", w.Code)
	}

	sess, _ := svc.CreateSession("admin")
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: sess.Token})
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("ws authed: %d", w.Code)
	}
}

func TestSessionCookieSecure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	authhttp.SetSessionCookie(c, "tok", time.Now().Add(time.Hour))
	cookies := w.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatal("expected secure cookie with X-Forwarded-Proto")
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.TLS = &tls.ConnectionState{}
	authhttp.SetSessionCookie(c, "tok2", time.Now().Add(time.Hour))
	cookies = w.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatal("expected secure cookie with TLS")
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	authhttp.ClearSessionCookie(c)
	authhttp.SetSessionCookie(c, "plain", time.Now().Add(time.Hour))
	cookies = w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected cookie")
	}
}

func TestGetSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	sess := &identityapi.Session{ID: "t", Username: "u"}
	c.Set("auth_session", sess)
	got, ok := authhttp.GetSession(c)
	if !ok || got.ID != "t" {
		t.Fatalf("GetSession: %+v %v", got, ok)
	}
	c.Set("auth_session", "bad")
	if _, ok := authhttp.GetSession(c); ok {
		t.Fatal("expected bad type")
	}
}

func TestValidateSessionExpired(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/exp.db")
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "admin", "secret", false)
	svc := auth.NewService(db, nil)
	session, err := svc.CreateSession("admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(session.Session).UpdateColumn("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateSession(t.Context(), session.Token); err == nil {
		t.Fatal("expected expired session error")
	}
}

func TestDisabledUserSessionRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/disabled.db")
	if err != nil {
		t.Fatal(err)
	}
	authtest.SeedAccount(t, db, "removed", "secret", false)
	authtest.SeedAccount(t, db, "kept", "secret", true)
	svc := &testedAuthHTTP{Service: auth.NewService(db, nil), HTTP: authhttp.NewHTTP(identity.NewAuth(db, nil).Ports)}
	removedSess, err := svc.Login(t.Context(), "removed", "secret")
	if err != nil {
		t.Fatal(err)
	}
	keptSess, err := svc.Login(t.Context(), "kept", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&store.Account{}).Where("username = ?", "removed").Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/protected", svc.APIMiddleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	r.GET("/sandbox/*path", svc.SandboxRedirectMiddleware(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"sandbox": true})
	})
	r.GET("/ws", func(c *gin.Context) {
		if _, ok := svc.RequireSession(c); ok {
			c.JSON(http.StatusOK, gin.H{"ws": true})
		}
	})
	do := func(path, token string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: authhttp.CookieName, Value: token})
		r.ServeHTTP(w, req)
		return w.Code
	}

	if code := do("/api/protected", keptSess.Token); code != http.StatusOK {
		t.Fatalf("kept user api: %d", code)
	}
	if code := do("/api/protected", removedSess.Token); code != http.StatusUnauthorized {
		t.Fatalf("removed user api: %d", code)
	}
	if code := do("/sandbox/x", removedSess.Token); code != http.StatusFound {
		t.Fatalf("removed user sandbox: %d", code)
	}
	if code := do("/ws", removedSess.Token); code != http.StatusUnauthorized {
		t.Fatalf("removed user ws: %d", code)
	}

	restarted := auth.NewService(db, nil)
	if _, err := restarted.ValidateSession(t.Context(), removedSess.Token); err == nil {
		t.Fatal("removed user session valid after restart")
	}
	if _, err := restarted.ValidateSession(t.Context(), keptSess.Token); err != nil {
		t.Fatalf("kept user session after restart: %v", err)
	}
}

func fixtureSession(s *store.Session) *identityapi.Session {
	return &identityapi.Session{
		ID: s.ID, Username: s.Username, AccountVersion: s.AccountVersion,
		ExpiresAt: s.ExpiresAt, CreatedAt: s.CreatedAt,
	}
}
