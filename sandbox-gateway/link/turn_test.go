package link

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTurnKeepsOperationAcrossOpens(t *testing.T) {
	op := TurnOperation("committed-id")
	if !validID(op) || op != TurnOperation("committed-id") || op == TurnOperation("next") || TurnOperation("") != "" {
		t.Fatal("invalid turn identity")
	}
	calls := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(serviceHeader) != "8" || r.Header.Get(portHeader) != "0" {
			t.Error("unexpected turn target")
		}
		calls <- r.Header.Get(OperationHeader)
		StreamError(w, ErrRelocate)
	}))
	defer srv.Close()
	tr := &http.Transport{DialContext: (&net.Dialer{}).DialContext}
	dial := func(id string) error { _, err := DialTurn(t.Context(), tr, srv.URL, "test", "launch", id); return err }
	if dial("") != ErrService || dial("not-a-turn") != ErrService {
		t.Fatal("missing operation accepted")
	}
	for range 2 {
		if err := dial(op); err != ErrRelocate || <-calls != op {
			t.Fatal("turn operation changed", err)
		}
	}
}
