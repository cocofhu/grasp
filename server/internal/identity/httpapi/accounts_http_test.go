package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func accountRoutes(s *HTTP) *gin.Engine {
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
	ports, _ := freshHTTPPorts(t)
	s := NewHTTP(ports)
	r := accountRoutes(s)
	do := func(method, path, body string, cookie *http.Cookie, status int, want string) *httptest.ResponseRecorder {
		t.Helper()
		return authRequest(t, r, method, "/api"+path, body, cookie, status, want)
	}
	doError := func(method, path, body string, cookie *http.Cookie, status int, code, message string) {
		t.Helper()
		w := do(method, path, body, cookie, status, `"code":"`+code+`"`)
		var failure struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Message != message || failure.Error != message {
			t.Fatalf("%s %s: got %s, want error and message %q", method, path, w.Body, message)
		}
	}
	do("GET", "/auth/setup", "", nil, 200, `"required":true`)
	doError("POST", "/auth/setup", strings.Repeat("x", 4097), nil, 413, "body_too_large", "request body too large")
	doError("POST", "/auth/setup", "{", nil, 400, "request_invalid", "invalid body")
	doError("POST", "/auth/setup", `{"setup_code":"invalid"}`, nil, 401, "invalid_setup_code", "invalid or expired setup code")
	code, err := ports.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	doError("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"?"}`, nil, 400, "invalid_username",
		"username must be 3-32 lowercase letters, digits, dots, underscores or hyphens")
	doError("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"owner","password":"short"}`, nil, 400, "invalid_password",
		"password must be at least 12 characters and at most 72 bytes")
	admin := do("POST", "/auth/setup", `{"setup_code":"`+code+`","username":"Owner","password":"fixture-owner-password","redirect":"/settings/account"}`,
		nil, 201, `"redirect":"/settings/account"`).Result().Cookies()[0]
	do("GET", "/auth/setup", "", nil, 200, `"required":false`)
	doError("POST", "/auth/setup", `{}`, nil, 409, "setup_complete", "setup is already complete")
	do("GET", "/auth/me", "", admin, 200, `"username":"owner"`)
	doError("PATCH", "/admin/accounts/owner", `{"is_admin":false}`, admin, 409, "last_admin", "at least one active administrator must remain")
	doError("PATCH", "/admin/accounts/unknown", `{"is_admin":false}`, admin, 404, "account_not_found", "account not found")
	doError("PUT", "/admin/accounts/owner/password", `{"new_password":"fixture-new-password"}`, admin, 403, "access_denied", "forbidden")
	newMember := `{"username":"member","password":"fixture-member-password"}`
	do("POST", "/admin/accounts", newMember, admin, 201, `"username":"member"`)
	doError("POST", "/admin/accounts", newMember, admin, 409, "account_exists", "username is already in use")
	list := do("GET", "/admin/accounts", "", admin, 200, `"username":"member"`)
	if strings.Contains(list.Body.String(), "password") {
		t.Fatal("account listing contains password material")
	}
	doError("POST", "/auth/login", `{"username":"member","password":"wrong"}`, nil, 401, "invalid_credentials", "invalid username or password")
	member := do("POST", "/auth/login", newMember, nil, 200, `"is_admin":false`).Result().Cookies()[0]
	doError("GET", "/admin/accounts", "", member, 403, "access_denied", "forbidden")
	doError("PUT", "/auth/password", `{"current_password":"wrong","new_password":"fixture-new-password"}`, member, 400,
		"current_password_incorrect", "current password is incorrect")
	changed := do("PUT", "/auth/password", `{"current_password":"fixture-member-password","new_password":"fixture-new-password"}`, member, 204, "")
	if cookies := changed.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("password change did not clear browser session")
	}
	doError("GET", "/auth/me", "", member, 401, "authentication_required", "unauthorized")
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
	ports, _ := freshHTTPPorts(t)
	s := NewHTTP(ports)
	code, err := ports.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session, err := ports.Installation.Setup(t.Context(), code, "owner", "fixture-owner-password")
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
	ports, _ := freshHTTPPorts(t)
	s := NewHTTP(ports)
	code, err := ports.Installation.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session, err := ports.Installation.Setup(t.Context(), code, "owner", "fixture-owner-password")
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
