package link

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A memory snapshot resumes the same process, including its initial environment.
// The provider must be able to replace just the new guest's launch credentials.
func TestRestoredRegistrationReadsCurrentIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner")
	agent := Agent{Instance: "same", Pool: "pool", Key: Issue("pool secret", "pool", "same"), Generation: "source", IdentityFile: path}
	seen := make(chan string, 2)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get(GenerationHeader) + "/" + r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	agent.RootCA = testCA(srv)
	var err error
	agent.client, err = agent.httpClient()
	if err != nil {
		t.Fatal(err)
	}
	dial := func() {
		if agent.connect(t.Context(), "wss"+srv.URL[5:]+RegistrationPath, echo) == nil {
			t.Fatal("unexpected upgrade")
		}
	}
	dial()
	for _, generation := range []string{"source", "new"} {
		key := Issue("pool secret", agent.Pool, agent.Instance)
		if err := os.WriteFile(path, []byte(key+"\n"+generation), 0600); err != nil {
			t.Fatal(err)
		}
		dial()
		select {
		case headers := <-seen:
			if headers != generation+"/Bearer "+key {
				t.Fatal("used another instance's credentials")
			}
		default:
			t.Fatal("missing registration")
		}
	}
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	dial()
	if len(seen) != 0 {
		t.Fatal("missing or incomplete identity fell back to the snapshot source")
	}
}
