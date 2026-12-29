package handlers_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/preview"
)

type thumbnailRecorder struct {
	*preview.Service
	reads, refreshes, clears []uint
}

func (s *thumbnailRecorder) ReadShot(_ context.Context, _ string, id uint, _ string, _ int) ([]byte, error) {
	s.reads = append(s.reads, id)
	return []byte("test-image"), nil
}

func (s *thumbnailRecorder) ChangeShot(_ context.Context, _ string, id uint, refresh bool) error {
	if refresh {
		s.refreshes = append(s.refreshes, id)
	} else {
		s.clears = append(s.clears, id)
	}
	return nil
}

func TestThumbnailRegistrationBounds(t *testing.T) {
	hn := newHarness(t)
	seedM4HTTPRows(t, hn, &conversationschema.Conversation{ID: "shot", UserID: "admin"})
	recorder := &thumbnailRecorder{Service: newPreviewFixture(hn.db, hn.h.Sbx.Manager())}
	hn.h.Preview = recorder
	const path = "/api/conversations/shot/preview/thumbnail"
	maxID := ^uint(0)
	last := strconv.FormatUint(uint64(maxID), 10)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, path}, {http.MethodPost, path + "/refresh"}, {http.MethodDelete, path},
	} {
		for _, id := range []string{"", "0", "-1", "no-id", "7abc", last + "0", "18446744073709551616"} {
			r := hn.do(route.method, route.path+"?registration="+id, nil)
			if r.Code != http.StatusNotFound {
				t.Fatalf("%s accepted registration %q: %d", route.method, id, r.Code)
			}
		}
		r := hn.do(route.method, route.path+"?registration="+last+"&w=640&v=1", nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s rejected the largest uint: %d %s", route.method, r.Code, r.Body)
		}
		if route.method == http.MethodGet && (r.Header().Get("Cache-Control") != "private, no-store" || r.Header().Get("Content-Type") != "image/webp") {
			t.Fatal("unexpected image headers", r.Header())
		}
	}
	for op, ids := range map[string][]uint{"read": recorder.reads, "refresh": recorder.refreshes, "clear": recorder.clears} {
		if len(ids) != 1 || ids[0] != maxID {
			t.Errorf("%s received registrations %v", op, ids)
		}
	}
}
