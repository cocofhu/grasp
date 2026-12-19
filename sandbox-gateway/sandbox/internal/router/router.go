package router

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"backend/internal/auth"
	"backend/internal/desktop"
	"backend/internal/handler"
	"backend/internal/projectchat"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
)

// Dependencies 注入路由依赖（前端从磁盘 webRoot 提供）。
type Dependencies struct {
	WebRoot       string // 含 index.html 与 static/ 的目录（绝对路径）
	Chats         *service.ChatManager
	Project       *projectchat.Manager
	Auth          *auth.Guard // 非 nil 且 Enabled() 时启用口令与登录页
	LoginHTMLPath string      // login.html 绝对路径（启用 Auth 时必填）
}

// New 构建 Gin 引擎并注册路由。
func New(deps *Dependencies) *gin.Engine {
	if deps == nil {
		panic("router.New: nil Dependencies")
	}
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger())
	r.Use(corsMiddleware())

	var activity handler.Runtime = deps.Chats
	if deps.Project != nil {
		activity = deps.Project
	}
	// Registered before the password guard: loopback-only, see handler.RuntimeBusy.
	r.GET("/api/runtime/busy", handler.RuntimeBusy(activity))
	r.GET("/api/runtime/activity", handler.RuntimeActivity(activity))

	if deps.Auth != nil && deps.Auth.Enabled() {
		r.Use(deps.Auth.Middleware())
		r.GET("/login", deps.Auth.LoginGET(deps.LoginHTMLPath))
		r.POST("/api/login", deps.Auth.LoginPOST())
		r.POST("/api/logout", deps.Auth.LogoutPOST())
	}

	staticDir := filepath.Join(deps.WebRoot, "static")
	r.Static("/assets", staticDir)

	indexFile := handler.IndexPath(deps.WebRoot)
	r.GET("/", handler.IndexHTML(indexFile))
	if project := deps.Project; project != nil {
		r.PUT("/api/chat-bindings/:id", project.Binding)
		r.DELETE("/api/chat-bindings/:id", project.Binding)
		for _, path := range []string{"/ws", "/api/prompt_queue", "/api/events", "/api/capabilities", "/api/models"} {
			r.GET(path, project.Proxy)
		}
		r.POST("/api/model", project.Proxy)
	} else {
		registerChat(r, deps.Chats)
		r.GET("/api/chats", handler.ChatsList(deps.Chats))
		r.POST("/api/chats", handler.ChatsCreate(deps.Chats))
		r.PATCH("/api/chats/:id", handler.ChatsRename(deps.Chats))
		r.DELETE("/api/chats/:id", handler.ChatsDelete(deps.Chats))
	}
	desktopPaths := desktop.DefaultPaths()
	desktopControl := desktop.NewControlStore(desktopPaths, nil)
	r.GET("/api/desktop/status", handler.DesktopStatus(activity, desktopPaths, desktopControl))
	r.PUT("/api/desktop/control", handler.DesktopControl(activity, desktopPaths, desktopControl))
	var clipboard handler.ClipboardMonitor
	r.GET("/api/desktop/clipboard", clipboard.State)
	r.PUT("/api/desktop/clipboard", clipboard.Set(handler.WriteDesktopClipboard))

	// SPA 回退：未知 GET 仍回 index
	r.NoRoute(func(c *gin.Context) {
		if c.Request.Method != http.MethodGet {
			c.Status(http.StatusNotFound)
			return
		}
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") {
			c.Status(http.StatusNotFound)
			return
		}
		c.File(indexFile)
	})

	return r
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// Serve 启动 HTTP；收到 SIGINT/SIGTERM 时优雅关闭（关闭监听并等待已有请求，含 WebSocket 连接）。
func Serve(addr string, e *gin.Engine) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	return serve(ln, e)
}

func serve(ln net.Listener, e *gin.Engine) error {
	srv := &http.Server{
		Handler: e,
	}

	errCh := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	log.Printf("acp-bridge started at http://%s (web: disk · Ctrl+C exits gracefully)", ln.Addr())

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	select {
	case err := <-errCh:
		return err
	case <-quit:
		log.Println("acp-bridge: got an exit signal, shutting down…")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			return fmt.Errorf("shut down the server: %w", err)
		}
		if err := <-errCh; err != nil {
			return err
		}
		log.Println("acp-bridge: exited")
		return nil
	}
}
