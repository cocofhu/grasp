package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	"backend/internal/auth"
	"backend/internal/config"
	"backend/internal/daemon"
	"backend/internal/logging"
	"backend/internal/projectchat"
	"backend/internal/router"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
	zlog "github.com/rs/zerolog/log"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "mcp" && os.Args[2] == "--stdio" {
		if !projectchat.RunStdio() {
			os.Exit(1)
		}
		return
	}
	logging.Init("universal-sandbox")
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(logging.StdBridge())

	ginMode := flag.String("gin-mode", "debug", "Gin mode: debug | release | test")
	webDir := flag.String("web", "web", "Static web directory containing index.html and static/ (relative to the working directory, or absolute)")
	password := flag.String("password", "", "Access password; when set, sign-in is required. ACP_BRIDGE_PASSWORD also sets it, with lower priority than this flag")
	model := flag.String("model", "", "Default Agent model (such as claude-sonnet); each session can pick another in the page. ACP_BRIDGE_MODEL also sets it, with lower priority than this flag")
	workerID := flag.String("chat-worker", "", "Serve an isolated Agent session over the inherited socket")
	flag.Parse()

	authPassword := strings.TrimSpace(*password)
	if authPassword == "" {
		authPassword = strings.TrimSpace(os.Getenv("ACP_BRIDGE_PASSWORD"))
	}

	agentModel := strings.TrimSpace(*model)
	if agentModel == "" {
		agentModel = strings.TrimSpace(os.Getenv("ACP_BRIDGE_MODEL"))
	}

	cfg := config.Config{
		GinMode: *ginMode,
		Model:   agentModel,
	}
	gin.SetMode(cfg.GinMode)

	if *workerID != "" {
		gin.SetMode(gin.ReleaseMode)
		chats := newChats(*workerID, agentModel)
		err := router.ServeWorker(chats)
		chats.Close()
		if err != nil {
			zlog.Fatal().Err(err).Msg("chat worker failed")
		}
		return
	}

	webRoot, err := filepath.Abs(*webDir)
	if err != nil {
		zlog.Fatal().Err(err).Str("web", *webDir).Msg("resolve web path failed")
	}
	indexPath := filepath.Join(webRoot, "index.html")
	if st, err := os.Stat(indexPath); err != nil || st.IsDir() {
		zlog.Fatal().Err(err).Str("path", indexPath).Msg("frontend index missing")
	}
	staticDir := filepath.Join(webRoot, "static")
	if st, err := os.Stat(staticDir); err != nil || !st.IsDir() {
		zlog.Fatal().Err(err).Str("path", staticDir).Msg("frontend static dir missing")
	}

	loginPath := filepath.Join(webRoot, "login.html")
	if authPassword != "" {
		if st, err := os.Stat(loginPath); err != nil || st.IsDir() {
			zlog.Fatal().Err(err).Str("path", loginPath).Msg("login page missing with auth enabled")
		}
	}

	deps := &router.Dependencies{
		WebRoot:       webRoot,
		Auth:          auth.NewGuard(authPassword),
		LoginHTMLPath: loginPath,
	}
	var closeRuntime func()
	if os.Getenv("GRASP_PROJECT_RUNTIME") == "1" {
		if deps.Auth == nil {
			zlog.Fatal().Msg("project runtime requires authentication")
		}
		deps.Project, err = projectchat.New(os.Getenv("WORKSPACE_DIR"), authPassword, service.MaxChatsFromEnv())
		if err != nil {
			zlog.Fatal().Err(err).Msg("invalid project runtime configuration")
		}
		closeRuntime = deps.Project.Close
	} else {
		deps.Chats = newChats(service.DefaultChatID, agentModel)
		deps.Chats.StartDefaultAgent()
		closeRuntime = deps.Chats.Close
	}
	engine := router.New(deps)
	activity := deps.Chats.RuntimeActivity
	if deps.Project != nil {
		activity = deps.Project.RuntimeActivity
	}
	err = daemon.Run(engine, activity)
	closeRuntime()
	if err != nil {
		zlog.Fatal().Err(err).Msg("project runtime stopped")
	}
}

func newChats(primary, agentModel string) *service.ChatManager {
	chats := service.NewSessionManager(primary)
	chats.SetDefaultModel(agentModel)
	if agentModel != "" {
		zlog.Info().Str("model", agentModel).Msg("agent default model")
	}
	if initial := strings.TrimSpace(os.Getenv("GRASP_INITIAL_CHAT_MODEL")); initial != "" && service.ModelSelectable(initial) {
		chats.Default().SetModel(initial)
		zlog.Info().Str("model", initial).Msg("conversation initial chat model")
	}
	if path, err := service.DefaultPointerPath(); err != nil {
		zlog.Warn().Err(err).Msg("agent session pointer is not persisted")
	} else {
		chats.Default().PersistSession(path)
	}
	return chats
}
