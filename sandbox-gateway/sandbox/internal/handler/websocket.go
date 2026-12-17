package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"backend/internal/acp"
	"backend/internal/correl"
	"backend/internal/i18n"
	"backend/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

func wsPayloadPreview(b []byte, maxLen int) string {
	if len(b) <= maxLen {
		return string(b)
	}
	return string(b[:maxLen]) + fmt.Sprintf("…(%d bytes total)", len(b))
}

// WebSocket 处理与前端的 ACP 控制消息；?chat=<id> 选择会话，缺省为 default。
func WebSocket(chats *service.ChatManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		bridge, ok := chats.Get(c.Query("chat"))
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "chat not found"})
			return
		}
		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			log.Printf("ws: WebSocket upgrade failed remote=%s: %v", c.ClientIP(), err)
			return
		}
		cid := correl.ID()
		remote := c.ClientIP()
		log.Printf("ws cid=%s remote=%s chat=%s: connected", cid, remote, bridge.ID())

		defer func() {
			bridge.UnregisterClient(conn)
			log.Printf("ws cid=%s remote=%s: disconnected", cid, remote)
		}()
		defer func() {
			if err := conn.Close(); err != nil {
				log.Printf("ws cid=%s: closing the connection failed: %v", cid, err)
			}
		}()

		if !bridge.RegisterClient(conn) {
			log.Printf("ws cid=%s chat=%s: the session was deleted, refusing the connection", cid, bridge.ID())
			return
		}

		if p := bridge.Session(); p != nil {
			if err := bridge.WriteJSONWS(conn, bridge.ConnectedPayload(p)); err != nil {
				log.Printf("ws cid=%s: syncing connected failed: %v", cid, err)
			} else {
				log.Printf("ws cid=%s: synced the current session sid=%s", cid, p.SessionID())
			}
		}
		bridge.BroadcastQueueState()

		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				var ce *websocket.CloseError
				if errors.As(err, &ce) {
					log.Printf("ws cid=%s: peer closed code=%d text=%q", cid, ce.Code, ce.Text)
				} else {
					log.Printf("ws cid=%s: ReadMessage ended: %v", cid, err)
				}
				return
			}
			var msg struct {
				Op string `json:"op"`
			}
			if err := json.Unmarshal(payload, &msg); err != nil {
				log.Printf("ws cid=%s: cannot parse the message JSON (ignored): %v body=%q", cid, err, wsPayloadPreview(payload, 180))
				continue
			}
			switch msg.Op {
			case "connect":
				if err := handleConnect(cid, conn, bridge, payload); err != nil {
					log.Printf("ws cid=%s: connect failed: %v", cid, err)
					if errors.Is(err, context.Canceled) {
						writeWSError(bridge, conn, i18n.T(i18n.MultiTabCancelled))
					} else {
						writeWSError(bridge, conn, acp.UserFacingAny(err))
					}
				}
			case "chat", "chat_command", "compact":
				chatOpID, err := handleChat(bridge, payload)
				if err != nil {
					log.Printf("ws cid=%s oid=%s: chat failed: %v", cid, chatOpID, err)
					writeWSError(bridge, conn, acp.UserFacingAny(err))
				}
			case "cancel":
				var body struct {
					OpID string `json:"opId"`
				}
				_ = json.Unmarshal(payload, &body)
				bridge.CancelPromptOp(body.OpID)
			case "steer":
				var body struct {
					OpID    string                `json:"opId"`
					SteerID string                `json:"steerId"`
					Text    string                `json:"text"`
					Images  []service.PromptImage `json:"images"`
				}
				if err := json.Unmarshal(payload, &body); err != nil {
					writeWSError(bridge, conn, i18n.T(i18n.SteerMalformed))
					continue
				}
				// The answer is a steer_ack; a cancel on this socket must not
				// wait behind the native delivery.
				go bridge.SteerTurn(body.OpID, body.SteerID, body.Text, body.Images)
			case "restart_agent":
				var body struct {
					PreserveHistory bool `json:"preserveHistory"`
				}
				_ = json.Unmarshal(payload, &body)
				restart := bridge.RestartAgent
				if body.PreserveHistory {
					restart = bridge.RestartChatContext
				}
				panel, err := restart()
				if err != nil {
					log.Printf("ws cid=%s: restart_agent failed: %v", cid, err)
					writeWSError(bridge, conn, acp.UserFacingAny(err))
				} else {
					bridge.Broadcast(bridge.ConnectedPayload(panel))
					bridge.BroadcastQueueState()
				}
			case "permission":
				var body struct {
					RpcID    string `json:"rpcId"`
					OptionID string `json:"optionId"`
				}
				if err := json.Unmarshal(payload, &body); err != nil {
					log.Printf("ws cid=%s: invalid permission message: %v", cid, err)
					writeWSError(bridge, conn, i18n.T(i18n.PermissionMalformed))
					continue
				}
				if err := bridge.ResolvePermission(body.RpcID, body.OptionID); err != nil {
					log.Printf("ws cid=%s: handling permission failed: %v", cid, err)
					writeWSError(bridge, conn, acp.UserFacingAny(err))
				}
			default:
				log.Printf("ws cid=%s: unknown op=%q", cid, msg.Op)
				writeWSError(bridge, conn, i18n.T(i18n.UnknownOperation, msg.Op))
			}
		}
	}
}

func handleConnect(cid string, conn *websocket.Conn, bridge *service.Bridge, payload []byte) error {
	cwd, fsRoot, mcp, auto, err := service.ParseConnect(payload)
	if err != nil {
		return err
	}
	noteToolsGeneration(bridge, payload)
	// 全局单例：由 agents.Current() 决定 provider/argv，不使用浏览器 JSON 里的 argv。
	// 始终走 EnsureAgent：已有会话且 MCP 无需升级时复用；空 MCP→非空时重建。
	log.Printf("ws cid=%s: connect will EnsureAgent cwd=%q fsRoot=%q", cid, cwd, fsRoot)
	sess, err := bridge.EnsureAgent(cwd, fsRoot, mcp, auto)
	if err != nil {
		log.Printf("ws cid=%s: EnsureAgent/handshake failed: %v", cid, err)
		return err
	}
	log.Printf("ws cid=%s sid=%s: handshake succeeded agent=%s", cid, sess.SessionID(), sess.Info().Name)
	var req struct {
		ConnectID string `json:"connectId"`
	}
	_ = json.Unmarshal(payload, &req)
	reply := bridge.ConnectedPayload(sess)
	reply["connectId"] = req.ConnectID
	if err := bridge.WriteJSONWS(conn, reply); err != nil {
		return err
	}
	bridge.BroadcastQueueState()
	return nil
}

// noteToolsGeneration hands the platform's MCP tool-list generation to the
// bridge; frames from the browser carry none.
func noteToolsGeneration(bridge *service.Bridge, payload []byte) {
	var body struct {
		Generation *int64 `json:"mcpToolsGeneration"`
	}
	if json.Unmarshal(payload, &body) == nil && body.Generation != nil {
		bridge.NoteToolsGeneration(*body.Generation)
	}
}

const maxChatClientOpIDLen = 128

// handleChat 返回最终入队使用的 opId（与客户端 opId/id 或服务端生成一致），便于与 prompt 日志 oid= 交叉检索。
func handleChat(bridge *service.Bridge, payload []byte) (opID string, err error) {
	var body struct {
		Generation string                `json:"compactGeneration"`
		Op         string                `json:"op"`
		Text       string                `json:"text"`
		Action     string                `json:"action"`
		Type       string                `json:"type"`
		Content    string                `json:"content"`
		OpID       string                `json:"opId"`
		ID         string                `json:"id"`
		Images     []service.PromptImage `json:"images"`
		// DeadlineSec overrides the bridge's total-duration limit for this turn.
		DeadlineSec int `json:"deadlineSec"`
		// IdleSec overrides the bridge's no-activity limit for this turn.
		IdleSec int `json:"idleSec"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return "", err
	}
	if body.Op == "compact" {
		if body.Generation == "" || body.OpID == "" || len(body.OpID) > maxChatClientOpIDLen || len(body.Images) != 0 || body.Text != "" || body.Content != "" {
			return body.OpID, errors.New("invalid compact frame")
		}
		return body.OpID, bridge.Compact(body.OpID, body.Generation)
	}
	noteToolsGeneration(bridge, payload)
	text := strings.TrimSpace(body.Text)
	if text == "" {
		text = strings.TrimSpace(body.Content)
	}
	act := strings.TrimSpace(body.Action)
	if act == "" {
		act = strings.TrimSpace(body.Type)
	}
	if body.Op == "chat_command" || (body.Text != "" && body.Content == "") {
		act = service.UserChatCommand
	}
	opID = strings.TrimSpace(body.OpID)
	if opID == "" {
		opID = strings.TrimSpace(body.ID)
	}
	if len(opID) > maxChatClientOpIDLen {
		opID = opID[:maxChatClientOpIDLen]
	}
	if opID == "" {
		opID = correl.ID()
	}
	var maxDuration, idle time.Duration
	if body.DeadlineSec > 0 {
		maxDuration = time.Duration(body.DeadlineSec) * time.Second
	}
	if body.IdleSec > 0 {
		idle = time.Duration(body.IdleSec) * time.Second
	}
	err = bridge.ChatWithLimits(text, opID, act, body.Images, maxDuration, idle)
	return opID, err
}

func writeWSError(bridge *service.Bridge, c *websocket.Conn, msg string) {
	b, err := json.Marshal(map[string]any{"op": "error", "message": msg})
	if err != nil {
		log.Printf("ws: building the error JSON failed: %v", err)
		return
	}
	if err := bridge.WriteTextWS(c, b); err != nil {
		log.Printf("ws: writing an error frame failed: %v (message: %q)", err, msg)
	}
}
