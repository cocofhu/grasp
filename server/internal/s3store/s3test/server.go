// Package s3test serves the S3 wire subset exercised by storage unit tests.
package s3test

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/config"
)

const bucket = "grasp-files"

func Config(t *testing.T) config.StorageS3Config {
	t.Helper()
	backend := &bucketServer{objects: make(map[string][]byte)}
	server := httptest.NewServer(backend)
	t.Cleanup(server.Close)
	return config.StorageS3Config{S3BucketConfig: config.S3BucketConfig{
		Bucket: bucket, Endpoint: server.URL, AccessKeyID: "test-id", SecretAccessKey: "test-secret", PathStyle: true,
	}}
}

type bucketServer struct {
	mu      sync.Mutex
	objects map[string][]byte
}

type object struct {
	Key string
}

func (s *bucketServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/"+bucket)
	if path == r.URL.Path {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(path, "/")
	switch {
	case key == "" && r.Method == http.MethodHead:
		w.WriteHeader(http.StatusOK)
	case key == "" && r.URL.Query().Has("list-type"):
		s.list(w, r.URL.Query().Get("prefix"))
	case key == "" && r.URL.Query().Has("delete"):
		s.deleteObjects(w, r)
	case r.Method == http.MethodPut:
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.objects[key] = data
		w.Header().Set("ETag", entityTag(data))
	case r.Method == http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		data, ok := s.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", entityTag(data))
		http.ServeContent(w, r, key, time.Time{}, bytes.NewReader(data))
	default:
		http.Error(w, "unexpected S3 request", http.StatusMethodNotAllowed)
	}
}

func entityTag(data []byte) string {
	return fmt.Sprintf("\"%x\"", sha256.Sum256(data))
}

func (s *bucketServer) list(w http.ResponseWriter, prefix string) {
	out := struct {
		XMLName     xml.Name `xml:"ListBucketResult"`
		IsTruncated bool
		Contents    []object
	}{}
	for key := range s.objects {
		if strings.HasPrefix(key, prefix) {
			out.Contents = append(out.Contents, object{Key: key})
		}
	}
	sort.Slice(out.Contents, func(a, b int) bool { return out.Contents[a].Key < out.Contents[b].Key })
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

func (s *bucketServer) deleteObjects(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Objects []object `xml:"Object"`
	}
	if err := xml.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid delete request", http.StatusBadRequest)
		return
	}
	for _, item := range body.Objects {
		delete(s.objects, item.Key)
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = io.WriteString(w, "<DeleteResult/>")
}
