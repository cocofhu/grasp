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

	"github.com/cocofhu/grasp/link"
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
	if deps.Auth != nil && deps.Auth.Enabled() {
		r.Use(deps.Auth.Middleware())
		r.GET("/login", deps.Auth.LoginGET(deps.LoginHTMLPath))
		r.POST("/api/login", deps.Auth.LoginPOST())
		r.POST("/api/logout", deps.Auth.LogoutPOST())
	}

	if project := deps.Project; project != nil {
		r.PUT("/api/chat-bindings/:id", project.Binding)
		r.DELETE("/api/chat-bindings/:id", project.Binding)
		for _, path := range []string{link.TurnStartPath, link.TurnObservePath, "/ws", "/api/prompt_queue", "/api/events", "/api/capabilities", "/api/models"} {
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

	if deps.Project == nil {
		registerStandaloneUI(r, deps.WebRoot)
	}
	return r
}

// The standalone UI manages its own chat list. A project Runtime only
// accepts requests bound to a conversation by the platform.
func registerStandaloneUI(r *gin.Engine, root string) {
	r.Static("/assets", filepath.Join(root, "static"))
	indexFile := handler.IndexPath(root)
	r.GET("/", handler.IndexHTML(indexFile))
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

	log.Printf("chat worker ready on %s", ln.Addr().Network())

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
