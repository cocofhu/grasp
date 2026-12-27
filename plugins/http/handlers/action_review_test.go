package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	"github.com/cocofhu/grasp/plugins/http/handlers/internal/ports"
	"github.com/cocofhu/grasp/plugins/http/mount"
)

type reviewConversation struct {
	ports.Conversation
	requests       int
	user, chat, id string
	choice         turn.ReviewChoice
}

func (s *reviewConversation) DecideActionReview(_ context.Context, chat, user, id string, choice turn.ReviewChoice) (bool, error) {
	s.requests++
	s.user, s.chat, s.id, s.choice = user, chat, id, choice
	return s.requests == 1, nil
}

func TestActionReviewHTTP(t *testing.T) {
	const id = "ea3e5a67-5c01-4b2f-9b65-755978221699"
	reviews := &reviewConversation{}
	h := Handlers{Conversation: reviews}
	r := gin.New()
	r.POST("/conversations/:id/queue/review", func(c *gin.Context) {
		c.Set(mount.DrawerUserKey, "alice")
		h.DecideConversationReview(c)
	})
	post := func(body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/conversations/chat/queue/review", strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("unexpected response %d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	post(`{"choice":"continue"}`, http.StatusBadRequest)
	post(`{"turnId":"`+id+`","choice":"repeat"}`, http.StatusBadRequest)
	body := `{"turnId":"` + id + `","choice":"continue","user":"bob"}`
	if got := post(body, http.StatusOK); got != `{"applied":true}` || reviews.user != "alice" || reviews.chat != "chat" || reviews.id != id || reviews.choice != turn.ReviewContinue {
		t.Fatalf("wrong review: %s %+v", got, reviews)
	}
	if got := post(body, http.StatusOK); got != `{"applied":false}` || reviews.requests != 2 {
		t.Fatalf("late result: %s", got)
	}
}
