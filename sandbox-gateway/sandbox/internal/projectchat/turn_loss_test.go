package projectchat

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/link"
)

func TestTurnLossRequiresStableAuthenticatedSlot(t *testing.T) {
	m, err := New(t.TempDir(), "fixture", 2)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET(link.TurnObservePath, m.Proxy)
	r.GET(link.TurnStartPath, m.Proxy)
	old := m.boot + ".one"
	check := func(path, original string, signed bool, status int, reason string) {
		t.Helper()
		uri := path + "?chat=chat&operation=" + link.TurnOperation("A") + "&epoch=2&after=4"
		req := httptest.NewRequest(http.MethodGet, uri, nil)
		req.Header.Set(generationHeader, original)
		if signed {
			mac := hmac.New(sha256.New, m.secret)
			_, _ = fmt.Fprintf(mac, "grasp-chat-v1\nGET\n%s\n%s\n", uri, original)
			req.Header.Set("X-Grasp-Chat", hex.EncodeToString(mac.Sum(nil)))
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		proof := w.Header().Get(link.TurnLossHeader)
		why, ok := link.VerifyTurnLoss(m.secret, uri, original, proof)
		if w.Code != status || why != reason || ok != (reason != "") || !ok && proof != "" {
			t.Fatalf("status=%d reason=%q valid=%v", w.Code, why, ok)
		}
	}
	check(link.TurnObservePath, old, false, 403, "")
	check(link.TurnStartPath, old, true, 404, "")
	check(link.TurnObservePath, "", true, 400, "")
	check(link.TurnObservePath, old, true, 410, "worker exited")
	check(link.TurnObservePath, "prior.one", true, 410, "runner restarted")
	finish, err := m.beginChange(t.Context(), "chat")
	if err != nil {
		t.Fatal(err)
	}
	check(link.TurnObservePath, old, true, 503, "")
	finish()
	w := &worker{generation: m.boot + ".two", done: make(chan struct{})}
	m.chats["chat"] = w
	check(link.TurnObservePath, old, true, 410, "worker replaced")
	close(w.done)
	check(link.TurnObservePath, old, true, 410, "worker exited")
	m.Close()
	check(link.TurnObservePath, old, true, 503, "")
}
