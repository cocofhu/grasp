package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	"backend/internal/auth"
	"backend/internal/config"
	"backend/internal/logging"
	"backend/internal/router"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

func main() {
	os.Exit(run())
}

func run() int {
	listen := flag.String("listen", "0.0.0.0:8765", "HTTP listen address (use 0.0.0.0:<port> to serve outside; not 0.0.0.1)")
	ginMode := flag.String("gin-mode", "debug", "Gin mode: debug | release | test")
	webDir := flag.String("web", "web", "Static web directory containing index.html and static/ (relative to the working directory, or absolute)")
	password := flag.String("password", "", "Access password; when set, sign-in is required. ACP_BRIDGE_PASSWORD also sets it, with lower priority than this flag")
	model := flag.String("model", "", "Default Agent model (such as claude-sonnet); each session can pick another in the page. ACP_BRIDGE_MODEL also sets it, with lower priority than this flag")
	flag.Parse()

	defer logging.Init("universal-sandbox")()
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(logging.StdBridge())

	authPassword := strings.TrimSpace(*password)
	if authPassword == "" {
		authPassword = strings.TrimSpace(os.Getenv("ACP_BRIDGE_PASSWORD"))
	}

	agentModel := strings.TrimSpace(*model)
	if agentModel == "" {
		agentModel = strings.TrimSpace(os.Getenv("ACP_BRIDGE_MODEL"))
	}

	cfg := config.Config{
		ListenAddr: *listen,
		GinMode:    *ginMode,
		Model:      agentModel,
	}
	gin.SetMode(cfg.GinMode)

	webRoot, err := filepath.Abs(*webDir)
	if err != nil {
		zlog.WithLevel(zerolog.FatalLevel).Err(err).Str("web", *webDir).Msg("resolve web path failed")
		return 1
	}
	indexPath := filepath.Join(webRoot, "index.html")
	if st, err := os.Stat(indexPath); err != nil || st.IsDir() {
		zlog.WithLevel(zerolog.FatalLevel).Err(err).Str("path", indexPath).Msg("frontend index missing")
		return 1
	}
	staticDir := filepath.Join(webRoot, "static")
	if st, err := os.Stat(staticDir); err != nil || !st.IsDir() {
		zlog.WithLevel(zerolog.FatalLevel).Err(err).Str("path", staticDir).Msg("frontend static dir missing")
		return 1
	}

	loginPath := filepath.Join(webRoot, "login.html")
	if authPassword != "" {
		if st, err := os.Stat(loginPath); err != nil || st.IsDir() {
			zlog.WithLevel(zerolog.FatalLevel).Err(err).Str("path", loginPath).Msg("login page missing with auth enabled")
			return 1
		}
	}

	chats := service.NewChatManager()
	chats.SetDefaultModel(agentModel)
	if agentModel != "" {
		zlog.Info().Str("model", agentModel).Msg("agent default model")
	}
	if initial := strings.TrimSpace(os.Getenv("GRASP_INITIAL_CHAT_MODEL")); initial != "" && service.ModelSelectable(initial) {
		chats.Default().SetModel(initial)
		zlog.Info().Str("model", initial).Msg("solo initial chat model")
	}
	if path, err := service.DefaultPointerPath(); err != nil {
		zlog.Warn().Err(err).Msg("agent session pointer is not persisted")
	} else {
		chats.Default().PersistSession(path)
	}
	chats.StartDefaultAgent()

	engine := router.New(&router.Dependencies{
		WebRoot:       webRoot,
		Chats:         chats,
		Auth:          auth.NewGuard(authPassword),
		LoginHTMLPath: loginPath,
	})

	zlog.Info().Str("listen", cfg.ListenAddr).Msg("acp-bridge listening")
	err = router.Serve(cfg.ListenAddr, engine)
	chats.Close()
	if err != nil {
		zlog.WithLevel(zerolog.FatalLevel).Err(err).Str("listen", cfg.ListenAddr).Msg("http server failed")
		return 1
	}
	return 0
}
