package gateway

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

// DefaultInjectBundleTTL is the lifetime of one set of bootstrap inputs.
const DefaultInjectBundleTTL = 30 * time.Minute

// BundleHandler serves only bytes verified by the shared bundle repository.
type BundleHandler struct {
	Store sandboxrecords.Bundles
}

// ServeHTTP is mounted only on the private bootstrap listener.
func (s BundleHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ref, ok := strings.CutPrefix(r.URL.Path, link.BootReadPath)
	if !ok || ref == "" || strings.Contains(ref, "/") || r.URL.RawQuery != "" || r.URL.RawPath != "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := bearerToken(r.Header.Get("Authorization"))
	data, err := s.Store.Read(r.Context(), ref, token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="config-home.tgz"`)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

func bearerToken(h string) string {
	h = strings.TrimSpace(h)
	if len(h) >= 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// PackConfigHomeTarGz builds the configuration archive for a bootstrap grant.
func PackConfigHomeTarGz(hostDir string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := writeConfigHomeTar(gz, hostDir); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	log.Debug().Int("bytes", buf.Len()).Str("dir", hostDir).Msg("packed config-home inject bundle")
	return buf.Bytes(), nil
}

// packGitInjectBundle carries the Git catalog (an empty one included) as
// root-only files, so startup.sh never falls back to ambient credentials.
func packGitInjectBundle(credentials []hostingapi.GitCredential) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeFile := func(name, body string, mode int64) error {
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		hdr := &tar.Header{
			Name: name,
			Mode: mode,
			Size: int64(len(body)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := io.WriteString(tw, body)
		return err
	}
	type entry struct {
		name, body string
		mode       int64
	}
	catalog, err := gitCatalogFiles(credentials)
	if err != nil {
		return nil, err
	}
	files := make([]entry, 0, len(catalog))
	for _, file := range catalog {
		files = append(files, entry{"git/" + file.name, file.body, 0o600})
	}
	for _, f := range files {
		if err := writeFile(f.name, f.body, f.mode); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// gitCatalogFile has a generated basename and a newline-terminated body.
// Catalog metadata and secrets never determine file paths: names are either
// manifest.json or a numeric index with a fixed suffix.
type gitCatalogFile struct {
	name string
	body string
}

// gitCatalogFiles validates and normalizes the credential catalog sent to a
// sandbox.
func gitCatalogFiles(credentials []hostingapi.GitCredential) ([]gitCatalogFile, error) {
	type catalogEntry struct {
		Index     int    `json:"index"`
		ID        string `json:"id"`
		Name      string `json:"name,omitempty"`
		Kind      string `json:"kind"`
		Scope     string `json:"scope"`
		Preferred bool   `json:"preferred"`
		Login     string `json:"login,omitempty"`
	}
	catalog := make([]catalogEntry, 0, len(credentials))
	var files []gitCatalogFile
	appendFile := func(name, body string) {
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		files = append(files, gitCatalogFile{name: name, body: body})
	}
	for i, credential := range credentials {
		switch credential.Kind {
		case hostingapi.CredentialGitHubHTTPS, hostingapi.CredentialGitLabHTTPS, hostingapi.CredentialSSH:
		default:
			return nil, fmt.Errorf("invalid git credential kind at index %d", i)
		}
		if strings.TrimSpace(credential.Secret) == "" {
			return nil, fmt.Errorf("empty git credential at index %d", i)
		}
		catalog = append(catalog, catalogEntry{i, credential.ID, credential.Name, credential.Kind, credential.Scope, credential.Preferred, credential.Login})
		secret := credential.Secret
		if credential.Kind != hostingapi.CredentialSSH {
			secret = strings.TrimSpace(secret)
		}
		appendFile(fmt.Sprintf("%d.secret", i), secret)
		if strings.TrimSpace(credential.KnownHosts) != "" {
			appendFile(fmt.Sprintf("%d.known_hosts", i), credential.KnownHosts)
		}
	}
	body, err := json.Marshal(catalog)
	if err != nil {
		return nil, err
	}
	appendFile("manifest.json", string(body))
	return files, nil
}
