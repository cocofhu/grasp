package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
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
		observeID := c.Query("observeOp")
		epoch, parseErr := strconv.ParseInt(c.Query("epoch"), 10, 64)
		if observeID != "" && (!strings.HasPrefix(observeID, "g-") || len(observeID) > maxChatClientOpIDLen || parseErr != nil || epoch <= 0) {
			c.AbortWithStatus(http.StatusBadRequest)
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

		// Do this before registration, including when there is no active
		// provider and the first response will be an idle queue snapshot.
		if observeID != "" {
			if err := bridge.ObservePrompt(service.Operation{OpID: observeID, Epoch: epoch}); err != nil {
				return
			}
		}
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
			case "chat", "chat_command":
				chatOpID, err := handleChat(bridge, payload)
				if err != nil {
					log.Printf("ws cid=%s oid=%s: chat failed: %v", cid, chatOpID, err)
					writeWSError(bridge, conn, acp.UserFacingAny(err))
				}
			case "cancel":
				var body service.Operation
				if err := json.Unmarshal(payload, &body); err != nil {
					continue
				}
				bridge.CancelPromptOp(body)
			case "steer":
				var body struct {
					service.Operation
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
				go bridge.SteerTurn(body.Operation, body.SteerID, body.Text, body.Images)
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
	var req struct {
		ConnectID      string          `json:"connectId"`
		Cwd            string          `json:"cwd"`
		FSRoot         string          `json:"fsRoot"`
		MCPServers     json.RawMessage `json:"mcpServers"`
		AutoPermission *bool           `json:"autoPermission"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.ConnectID) == "" {
		return errors.New("missing connect ID")
	}
	log.Printf("ws cid=%s: connect will EnsureAgent cwd=%q fsRoot=%q", cid, req.Cwd, req.FSRoot)
	sess, err := bridge.EnsureAgent(req.Cwd, req.FSRoot, req.MCPServers, req.AutoPermission)
	if err != nil {
		log.Printf("ws cid=%s: EnsureAgent/handshake failed: %v", cid, err)
		return err
	}
	log.Printf("ws cid=%s sid=%s: handshake succeeded agent=%s", cid, sess.SessionID(), sess.Info().Name)
	reply := bridge.ConnectedPayload(sess)
	reply["connectId"] = req.ConnectID
	if err := bridge.WriteJSONWS(conn, reply); err != nil {
		return err
	}
	bridge.BroadcastQueueState()
	return nil
}

const maxChatClientOpIDLen = 128

// handleChat submits one explicitly identified operation to the selected conversation.
func handleChat(bridge *service.Bridge, payload []byte) (opID string, err error) {
	var body struct {
		Op   string `json:"op"`
		Text string `json:"text"`
		service.Operation
		Images []service.PromptImage `json:"images"`
		// DeadlineSec overrides the bridge's total-duration limit for this turn.
		DeadlineSec int `json:"deadlineSec"`
		// IdleSec overrides the bridge's no-activity limit for this turn.
		IdleSec int `json:"idleSec"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return "", err
	}
	opID = strings.TrimSpace(body.OpID)
	if opID == "" || len(opID) > maxChatClientOpIDLen {
		return "", errors.New("invalid chat operation ID")
	}
	act := "chat"
	if body.Op == "chat_command" {
		act = service.UserChatCommand
	}
	var maxDuration, idle time.Duration
	if body.DeadlineSec > 0 {
		maxDuration = time.Duration(body.DeadlineSec) * time.Second
	}
	if body.IdleSec > 0 {
		idle = time.Duration(body.IdleSec) * time.Second
	}
	err = bridge.ChatWithLimits(body.Text, body.Operation, act, body.Images, maxDuration, idle)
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
