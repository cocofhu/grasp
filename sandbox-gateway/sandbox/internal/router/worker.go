package router

import (
	"crypto/hmac"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"syscall"

	"backend/internal/desktop"
	"backend/internal/handler"
	"backend/internal/projectchat"
	"backend/internal/service"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/link"
)

// ServeWorker exposes a single chat on the inherited Unix socket only.
// A short-lived capability arrives on stdin and never enters the CLI env.
func ServeWorker(chats *service.ChatManager) error {
	file := os.NewFile(3, "chat.sock")
	if file == nil {
		return errors.New("missing chat socket")
	}
	ln, err := net.FileListener(file)
	_ = file.Close()
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	token, err := io.ReadAll(io.LimitReader(os.Stdin, 128))
	if err != nil || len(token) < 20 {
		return errors.New("missing worker token")
	}
	watch := os.NewFile(4, "supervisor")
	if watch == nil {
		return errors.New("missing supervisor descriptor")
	}
	syscall.CloseOnExec(4)
	go func() {
		_, _ = io.Copy(io.Discard, watch)
		_ = watch.Close()
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	chats.Default().ReleaseDesktop = desktop.ReleaseChat
	if os.Getenv("GRASP_WORKER_MCP") == "1" {
		chats.Default().BeginPlatformTurn = projectchat.BeginPlatformTurn
	}
	_ = os.Unsetenv("GRASP_WORKER_MCP")
	generation := os.Getenv("GRASP_WORKER_GENERATION")
	_ = os.Unsetenv("GRASP_WORKER_GENERATION")
	if generation == "" {
		return errors.New("missing worker generation")
	}
	return serve(ln, workerRouter(chats, token, generation))
}

func workerRouter(chats *service.ChatManager, token []byte, generation string) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery(), func(c *gin.Context) {
		if !hmac.Equal(token, []byte(c.GetHeader("X-Grasp-Worker"))) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	})
	r.GET(projectchat.ActivityPath, func(c *gin.Context) {
		if c.Query("idle") == "1" {
			c.JSON(http.StatusOK, gin.H{"releasable": chats.WorkerReleasable()})
			return
		}
		busy, _ := chats.RuntimeActivity()
		c.JSON(http.StatusOK, gin.H{"busy": busy})
	})
	r.GET(link.TurnStartPath, handler.Turn(chats, generation))
	r.GET(link.TurnObservePath, handler.Turn(chats, generation))
	registerChat(r, chats)
	return r
}

func registerChat(r *gin.Engine, chats *service.ChatManager) {
	r.GET("/ws", handler.WebSocket(chats))
	r.GET("/api/prompt_queue", handler.PromptQueue(chats))
	r.GET("/api/events", handler.EventsBefore(chats))
	r.GET("/api/capabilities", handler.Capabilities(chats.Default()))
	r.GET("/api/models", handler.ModelsGET(chats))
	r.POST("/api/model", handler.ModelPOST(chats))
}
