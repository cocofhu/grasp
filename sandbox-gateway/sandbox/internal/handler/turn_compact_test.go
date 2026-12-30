package handler

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"backend/internal/provider"
	"backend/internal/service"

	"github.com/cocofhu/grasp/link"
	"github.com/gorilla/websocket"
)

// An expired stdio grant normally forces a process refresh before the next
// prompt. Compaction must use the negotiated native session without a grant.
func TestManagedCompactRetainsSession(t *testing.T) {
	effects := installCountingAgent(t)
	path := filepath.Join(os.Getenv("HOME"), "codex")
	cli, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const cmd = `    *'"method":"thread/compact/start"'*)
      printf 'compact\n' >> "$EFFECT_FILE"
      printf '{"id":%s,"result":{}}\n' "$id"
      printf '{"method":"turn/started","params":{"threadId":"fake-thread","turn":{"id":"shrink"}}}\n'
      printf '{"method":"item/completed","params":{"threadId":"fake-thread","turnId":"shrink","item":{"type":"contextCompaction","id":"item"}}}\n'
      printf '{"method":"turn/completed","params":{"threadId":"fake-thread","turn":{"id":"shrink","status":"completed"}}}\n' ;;
`
	if err = os.WriteFile(path, []byte(strings.Replace(string(cli), "    *) printf", cmd+"    *) printf", 1)), 0700); err != nil {
		t.Fatal(err)
	}
	chats := service.NewSessionManager("chat")
	var grants atomic.Int32
	chats.Default().BeginPlatformTurn = func(context.Context, string, bool) (provider.PlatformCall, func()) {
		grants.Add(1)
		return nil, func() {}
	}
	base := serveTurnWorker(t, "one", chats)
	prepareTurnWorker(t, base)
	run := func(id string, epoch int, compact bool) {
		t.Helper()
		op := link.TurnOperation(id)
		c, _, err := websocket.DefaultDialer.Dial(base+link.TurnStartPath+"?chat=chat&after=0&epoch="+strconv.Itoa(epoch)+"&operation="+op, http.Header{"X-Grasp-Generation": {"one"}})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
		request := map[string]any{"op": link.TurnStart, "opId": op, "epoch": epoch}
		if compact {
			request["compactGeneration"] = 1
		} else {
			request["text"] = "count"
		}
		if err := c.WriteJSON(request); err != nil {
			t.Fatal(err)
		}
		d := nextDelivery(t, c)
		d.Op, d.ReplyID = link.TurnAck, "reply:"+id
		if err := c.WriteJSON(d); err != nil || nextDelivery(t, c).Op != link.TurnReleased {
			t.Fatal("release", err)
		}
	}
	run("prompt", 2, false)
	run("summary", 3, true)
	run("next", 4, false)
	raw, err := os.ReadFile(effects)
	if err != nil || string(raw) != "native\nappend\ncompact\nnative\nappend\n" || grants.Load() != 2 {
		t.Fatalf("effects %q, grants %d, error %v", raw, grants.Load(), err)
	}
}

func TestCompactRefusesMixedAndUnscopedFrames(t *testing.T) {
	for _, raw := range []string{
		`{"op":"chat","compactGeneration":7,"opId":"one"}`,
		`{"op":"turn/start","compactGeneration":7,"opId":"one","text":"input"}`,
		`{"op":"turn/start","compactGeneration":7,"opId":"one","images":[{}]}`,
	} {
		if _, err := handleChat(nil, []byte(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}
