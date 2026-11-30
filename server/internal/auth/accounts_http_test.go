package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func accountRoutes(s *Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(s.APIMiddleware())
	r.GET("/api/auth/setup", s.SetupStatusHandler)
	r.POST("/api/auth/setup", s.SetupHandler)
	r.POST("/api/auth/login", s.LoginHandler)
	r.GET("/api/auth/me", s.MeHandler)
	r.PUT("/api/auth/password", s.ChangePasswordHandler)
	r.GET("/api/admin/accounts", s.ListAccountsHandler)
	r.POST("/api/admin/accounts", s.CreateAccountHandler)
	r.PATCH("/api/admin/accounts/:username", s.UpdateAccountHandler)
	r.PUT("/api/admin/accounts/:username/password", s.ResetPasswordHandler)
	return r
}

func authRequest(t *testing.T, r http.Handler, method, path, body string, cookie *http.Cookie, status int, want string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	record := httptest.NewRecorder()
	r.ServeHTTP(record, req)
	if record.Code != status || !strings.Contains(record.Body.String(), want) {
		t.Fatalf("%s %s: got %d %s, want %d and %q", method, path, record.Code, record.Body, status, want)
	}
	return record
}

func TestAccountHTTPSetupAndManagement(t *testing.T) {
	s, _ := freshAuth(t)
	r := accountRoutes(s)
	do := func(method, path, body string, cookie *http.Cookie, status int, want string) *httptest.ResponseRecorder {
		t.Helper()
		return authRequest(t, r, method, "/api"+path, body, cookie, status, want)
	}
	do("GET", "/auth/setup", "", nil, 200, `"required":true`)
	do("POST", "/auth/setup", strings.Repeat("x", 4097), nil, 413, "body_too_large")
	do("POST", "/auth/setup", "{", nil, 400, "invalid_body")
	do("POST", "/auth/setup", `{"setup_code":"invalid"}`, nil, 401, "invalid_setup_code")
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	do("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"?"}`, nil, 400, "invalid_username")
	do("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"owner","password":"short"}`, nil, 400, "invalid_password")
	admin := do("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"Owner","password":"fixture-owner-password","redirect":"/settings/account"}`,
		nil, 201, `"redirect":"/settings/account"`).Result().Cookies()[0]
	do("GET", "/auth/setup", "", nil, 200, `"required":false`)
	do("POST", "/auth/setup", `{}`, nil, 409, "setup_complete")
	do("GET", "/auth/me", "", admin, 200, `"username":"owner"`)
	do("PATCH", "/admin/accounts/owner", `{"is_admin":false}`, admin, 409, "last_admin")
	do("PATCH", "/admin/accounts/unknown", `{"is_admin":false}`, admin, 404, "account_not_found")
	do("PUT", "/admin/accounts/owner/password", `{"new_password":"fixture-new-password"}`, admin, 403, "forbidden")
	newMember := `{"username":"member","password":"fixture-member-password"}`
	do("POST", "/admin/accounts", newMember, admin, 201, `"username":"member"`)
	do("POST", "/admin/accounts", newMember, admin, 409, "account_exists")
	list := do("GET", "/admin/accounts", "", admin, 200, `"username":"member"`)
	if strings.Contains(list.Body.String(), "password") {
		t.Fatal("account listing contains password material")
	}
	member := do("POST", "/auth/login", newMember, nil, 200, `"is_admin":false`).Result().Cookies()[0]
	do("GET", "/admin/accounts", "", member, 403, "forbidden")
	do("PUT", "/auth/password", `{"current_password":"wrong","new_password":"fixture-new-password"}`, member, 400, "invalid_credentials")
	changed := do("PUT", "/auth/password", `{"current_password":"fixture-member-password","new_password":"fixture-new-password"}`, member, 204, "")
	if cookies := changed.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("password change did not clear browser session")
	}
	do("GET", "/auth/me", "", member, 401, "unauthorized")
	do("PUT", "/admin/accounts/member/password", `{"new_password":"fixture-reset-password"}`, admin, 204, "")
	do("PATCH", "/admin/accounts/member", `{"disabled":true}`, admin, 200, `"disabled":true`)
	do("PATCH", "/admin/accounts/member", `{"disabled":false,"is_admin":true}`, admin, 200, `"is_admin":true`)
	do("PATCH", "/admin/accounts/member", `{}`, admin, 200, `"disabled":false`)
	demoted := do("PATCH", "/admin/accounts/owner", `{"is_admin":false}`, admin, 200, `"is_admin":false`)
	if cookies := demoted.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("role change did not revoke the acting administrator")
	}
}

func TestWebSocketUpgradeUsesSessionConnection(t *testing.T) {
	s, _ := freshAuth(t)
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.setup(code, "owner", "fixture-owner-password")
	if err != nil {
		t.Fatal(err)
	}
	r := accountRoutes(s)
	r.GET("/api/events", func(c *gin.Context) {
		if _, ok := c.Writer.(*sessionWriter); !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("connected"))
	})
	server := httptest.NewServer(r)
	defer server.Close()
	headers := http.Header{"Cookie": {(&http.Cookie{Name: CookieName, Value: session.Token}).String()}}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/api/events", headers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, message, err := conn.ReadMessage(); err != nil || string(message) != "connected" {
		t.Fatalf("upgrade did not forward event: %q %v", message, err)
	}
}

func TestPasswordChangeIsRateLimited(t *testing.T) {
	s, _ := freshAuth(t)
	code, err := s.IssueSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.setup(code, "owner", "fixture-owner-password")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: CookieName, Value: session.Token}
	now := time.Now()
	for range attemptsPerAccountPerIP {
		if !s.attempts.allow("192.0.2.1", session.Username, now) {
			t.Fatal("fixture reached the account limit early")
		}
	}
	authRequest(t, accountRoutes(s), http.MethodPut, "/api/auth/password",
		`{"current_password":"fixture-owner-password","new_password":"fixture-next-password"}`, cookie, 429, "rate_limited")
}
