package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"

	"github.com/cocofhu/grasp/link"
)

var ErrBootstrapRequired = errors.New("the configured sandbox image requires a full bootstrap batch")

// Delivery addresses are mutable network settings, outside the pool identity.
type Delivery struct {
	Origin string
	Source string
	client *http.Client
}

func NewDelivery(origin, source string) (*Delivery, error) {
	for _, address := range []string{origin, source} {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
			address != u.Scheme+"://"+u.Host {
			return nil, errors.New("expected an HTTP(S) bootstrap origin without a path or credentials")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	return &Delivery{Origin: origin, Source: source, client: &http.Client{
		Transport: transport, Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type bootManifest struct {
	Pool       string          `json:"pool"`
	Instance   string          `json:"instance"`
	Generation string          `json:"generation"`
	Batch      string          `json:"batch"`
	Files      []link.BootFile `json:"files"`
}

type bootGrant struct {
	// A retained start may refresh just Runtime. Keep the last complete
	// batch private for reinstall, with its original expiry and revocation.
	Full       *link.Bootstrap
	Inputs     link.Bootstrap
	Generation string
}

func (b bootGrant) manifest(pool, id string) ([]byte, string) {
	grant := sha256.Sum256([]byte(b.Inputs.Grant))
	data, _ := json.Marshal(bootManifest{pool, id, b.Generation, hex.EncodeToString(grant[:]), b.Inputs.Files})
	mode := "full"
	if len(b.Inputs.Files) == 1 {
		mode = "resume"
	}
	return data, fmt.Sprintf("/bootstrap/%s/%s/%x", id, mode, sha256.Sum256(data))
}

func validBatch(b *link.Bootstrap, full bool) bool {
	if len(b.Files) == 0 || len(b.Files) > 3 || !time.Now().Before(b.Until) || !validRef(b.Grant) || len(b.Token) < 16 || strings.ContainsAny(b.Token, " \r\n") {
		return false
	}
	roles := map[string]bool{}
	for _, f := range b.Files {
		sum, err := hex.DecodeString(f.Digest)
		if err != nil || len(sum) != sha256.Size || f.Digest != strings.ToLower(f.Digest) || f.Size <= 0 || f.Size == 1<<63-1 || roles[f.Role] {
			return false
		}
		roles[f.Role] = true
		switch f.Role {
		case link.BootGit, link.BootRuntime:
			if f.Destination != "" {
				return false
			}
		case link.BootConfig:
			if !path.IsAbs(f.Destination) || f.Destination == "/" || path.Clean(f.Destination) != f.Destination {
				return false
			}
		default:
			return false
		}
	}
	return b.Files[len(b.Files)-1].Role == link.BootRuntime &&
		((full && b.Files[0].Role == link.BootGit) || (!full && len(b.Files) == 1))
}

func validRef(ref string) bool {
	id, nonce, ok := strings.Cut(ref, ".")
	return ok && id != "" && nonce != "" && !strings.Contains(nonce, ".") && url.PathEscape(ref) == ref && !strings.ContainsAny(ref, ":@+&=$")
}

// Seal the upstream capability even on Docker, where the spec is plaintext.
// Changing the guest ticket, allocation or URL invalidates this envelope.
func (p Pool) bootCipher(spec driver.Spec) (cipher.AEAD, []byte, error) {
	key := sha256.Sum256([]byte("grasp-bootstrap/v1\x00" + p.Secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	scope, _ := json.Marshal([]string{p.ID, spec.ID, binding(spec.Env), spec.Env["GRASP_RUNTIME_URL"], spec.Env["SANDBOX_INJECT_HEADERS"]})
	return aead, scope, err
}

func (s *SandboxService) issueBoot(spec *driver.Spec, inputs *link.Bootstrap, full bool) error {
	if inputs == nil {
		if spec.Bootstrap != "" {
			return ErrRestoreInputs
		}
		return nil
	}
	if s.cfg.Delivery == nil || !validBatch(inputs, full) {
		return ErrRestoreInputs
	}
	b := bootGrant{Inputs: *inputs, Generation: rand.Text()}
	if !full {
		previous, err := s.cfg.Pool.unsealBoot(*spec)
		if err != nil {
			return err
		}
		b.Full = previous.fullBatch()
	}
	spec.Env[link.GenerationEnv] = b.Generation
	_, route := b.manifest(s.cfg.Pool.ID, spec.ID)
	spec.Env["GRASP_RUNTIME_URL"] = s.cfg.Delivery.Origin + route
	spec.Env["SANDBOX_INJECT_HEADERS"] = "Authorization: Bearer " + rand.Text()
	return s.cfg.Pool.sealBoot(spec, b)
}

func (b bootGrant) fullBatch() *link.Bootstrap {
	if len(b.Inputs.Files) > 1 {
		return &b.Inputs
	}
	return b.Full
}

func (p Pool) sealBoot(spec *driver.Spec, b bootGrant) error {
	aead, scope, err := p.bootCipher(*spec)
	if err != nil {
		return err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	spec.Bootstrap = base64.RawStdEncoding.EncodeToString(aead.Seal(nil, nil, data, scope))
	return nil
}

func (p Pool) openBoot(spec driver.Spec) (bootGrant, error) {
	b, err := p.unsealBoot(spec)
	if err != nil || !b.Inputs.Until.After(time.Now()) {
		return bootGrant{}, ErrRestoreInputs
	}
	return b, nil
}

func (p Pool) unsealBoot(spec driver.Spec) (bootGrant, error) {
	var grant bootGrant
	blob, err := base64.RawStdEncoding.DecodeString(spec.Bootstrap)
	if err != nil || len(blob) == 0 {
		return grant, ErrRestoreInputs
	}
	aead, scope, err := p.bootCipher(spec)
	if err != nil {
		return grant, err
	}
	data, err := aead.Open(nil, nil, blob, scope)
	if err != nil || json.Unmarshal(data, &grant) != nil {
		return grant, ErrRestoreInputs
	}
	return grant, nil
}

func (s *SandboxService) prepareReinstallBoot(spec *driver.Spec) error {
	var inputs *link.Bootstrap
	if spec.Bootstrap != "" {
		grant, err := s.cfg.Pool.unsealBoot(*spec)
		if err != nil {
			return errors.Join(ErrReinstallRejected, err)
		}
		inputs = grant.fullBatch()
		if inputs == nil || !validBatch(inputs, true) {
			return errors.Join(ErrReinstallRejected, ErrBootstrapRequired)
		}
	}
	if spec.Bootstrap == "" && s.cfg.Delivery != nil && spec.Image == s.cfg.Image {
		return errors.Join(ErrReinstallRejected, ErrBootstrapRequired)
	}
	if err := s.cfg.Pool.attach(spec.ID, spec.Env, spec.Labels); err != nil {
		return err
	}
	return s.issueBoot(spec, inputs, true)
}

// Admission keeps the lifecycle lock during asynchronous provisioning. Fetch
// reads the committed record without taking that lock or waiting for running.
func (s *SandboxService) authorizeBoot(ctx context.Context, id, auth string) (bootGrant, error) {
	var empty bootGrant
	row, err := s.store.Get(ctx, id)
	if err != nil || (row.Status != models.StatusCreating && row.Status != models.StatusRunning && !(row.Status == models.StatusPulling && pendingReinstall(row))) {
		return empty, ErrRestoreInputs
	}
	spec, err := s.specForStart(row)
	if err != nil || auth == "" || subtle.ConstantTimeCompare([]byte(spec.Env["SANDBOX_INJECT_HEADERS"]), []byte("Authorization: "+auth)) != 1 {
		return empty, ErrRestoreInputs
	}
	return s.cfg.Pool.openBoot(spec)
}

// BootstrapHandler is the only handler on the guest-facing listener.
func (s *SandboxService) BootstrapHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	prefix, ok := strings.CutPrefix(r.URL.Path, "/bootstrap/")
	id, _, _ := strings.Cut(prefix, "/")
	if !ok || id == "" || r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.RawPath != "" || s.cfg.Delivery == nil {
		http.NotFound(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	grant, err := s.authorizeBoot(r.Context(), id, auth)
	if err != nil {
		http.Error(w, "unavailable", http.StatusUnauthorized)
		return
	}
	manifest, route := grant.manifest(s.cfg.Pool.ID, id)
	if r.URL.Path == route {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(manifest)
		return
	}
	for _, file := range grant.Inputs.Files {
		if r.URL.Path != route+"/"+file.Role+"/"+file.Digest {
			continue
		}
		data, err := s.cfg.Delivery.read(r.Context(), grant.Inputs, file)
		if err != nil {
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		current, err := s.authorizeBoot(r.Context(), id, auth)
		if err != nil || current.Generation != grant.Generation {
			http.Error(w, "unavailable", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		_, _ = w.Write(data)
		return
	}
	http.NotFound(w, r)
}

// Ask the owner to verify every required object before a destructive
// replacement. HEAD uses the same B5 ownership and digest checks as GET.
func (s *SandboxService) checkReplacementBatch(ctx context.Context, spec driver.Spec) error {
	if spec.Bootstrap == "" {
		return nil
	}
	grant, err := s.cfg.Pool.openBoot(spec)
	if err != nil || !validBatch(&grant.Inputs, true) {
		return ErrRestoreInputs
	}
	for _, file := range grant.Inputs.Files {
		resp, err := s.cfg.Delivery.request(ctx, http.MethodHead, grant.Inputs, file)
		if err != nil {
			return ErrRestoreInputs
		}
		_ = resp.Body.Close()
	}
	if !grant.Inputs.Until.After(time.Now()) {
		return ErrRestoreInputs
	}
	return nil
}

func (d *Delivery) request(ctx context.Context, method string, b link.Bootstrap, file link.BootFile) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, d.Source+link.BootReadPath+b.Grant+"."+file.Digest, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.Token)
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength != file.Size {
		_ = resp.Body.Close()
		return nil, ErrRestoreInputs
	}
	return resp, nil
}

func (d *Delivery) read(ctx context.Context, b link.Bootstrap, file link.BootFile) ([]byte, error) {
	resp, err := d.request(ctx, http.MethodGet, b, file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, file.Size+1))
	if err != nil || int64(len(data)) != file.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != file.Digest {
		return nil, ErrRestoreInputs
	}
	return data, nil
}
