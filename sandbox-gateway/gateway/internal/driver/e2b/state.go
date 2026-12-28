package e2b

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"sandbox-gateway/internal/driver"
)

// This is a private recovery journal, separate from gateway API records. E2B's
// GET response does not return private traffic credentials. Losing the encrypted record
// loses the ability to reconnect; the provider lease still bounds guest life.
type record struct {
	revision      string
	CredentialID  string `json:"credentialID"`
	WorkspaceDir  string `json:"workspaceDir,omitempty"`
	RunnerBinding string `json:"runnerBinding,omitempty"`
	// Interrupted or failed bootstrap is distinct from deleting a previously ready guest.
	IncompleteCreate bool             `json:"incompleteCreate,omitempty"`
	Restore          *snapshotRestore `json:"restore,omitempty"`
	RecoveryPoints   []recoveryPoint  `json:"recoveryPoints,omitempty"`
	CaptureName      string           `json:"captureName,omitempty"`
	LatestSnapshotID string           `json:"latestSnapshotID,omitempty"`
	BackupKeep       int              `json:"backupKeep,omitempty"`
	PausePending     bool             `json:"pausePending,omitempty"`
	ConnectPending   bool             `json:"connectPending,omitempty"`
	// Persist discoveries before DELETE: the provider's live list no longer
	// includes a guest whose asynchronous snapshot cleanup is still pending.
	CleanupIDs     []string        `json:"cleanupIDs,omitempty"`
	UncertainUntil time.Time       `json:"uncertainUntil,omitempty"`
	Version        int             `json:"version"`
	Owner          string          `json:"owner"`
	ID             string          `json:"id"`
	Provider       Sandbox         `json:"provider"`
	EnvdToken      string          `json:"envdToken"`
	TrafficToken   string          `json:"trafficToken"`
	Phase          string          `json:"phase"`
	CreatedAt      time.Time       `json:"createdAt"`
	Secrets        []string        `json:"secrets"`
	Profile        TemplateProfile `json:"profile"`
}

type entry struct {
	mu       sync.Mutex
	statusAt time.Time
	status   driver.Status
	record   record
	// leaseCapAt is the capped provider expiry last reported, so each cap is
	// logged once rather than on every renewal.
	leaseCapAt time.Time
	// cancel is protected by Driver.mu so Destroy can interrupt bootstrap
	// before waiting for the entry's lifecycle lock.
	cancel func()
}

// Journal commits can survive client disconnects, but must stop on lock loss.
func (d *Driver) journalContext() context.Context {
	if d.lifetime != nil {
		return d.lifetime
	}
	return context.Background()
}

// The API has no portable account identifier across E2B and AGS. Pin
// the configured credential so a foreign account's 404 cannot retire a guest.
func (o Options) credentialID() string {
	mac := hmac.New(sha256.New, []byte(o.APIKey))
	mac.Write([]byte("gateway/e2b/credential/v1/" + o.OwnerID))
	return hex.EncodeToString(mac.Sum(nil))
}

func (d *Driver) save(r *record) error {
	r.CredentialID = d.opts.credentialID()
	r.Version, r.Owner = 3, d.opts.OwnerID
	r.EnvdToken, r.TrafficToken = r.Provider.EnvdAccessToken, r.Provider.TrafficAccessToken
	data, err := json.Marshal(r)
	if err != nil {
		return errors.New("cannot encode private E2B recovery state")
	}
	ctx, cancel := context.WithTimeout(d.journalContext(), 8*time.Second)
	defer cancel()
	rev, err := d.opts.Cluster.Write(ctx, "e2b/"+r.ID, r.revision, string(data))
	if err == nil {
		r.revision = rev
	}
	return err
}

func (d *Driver) load(ctx context.Context, id string) error {
	data, rev, err := d.opts.Cluster.Read(ctx, "e2b/"+id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var r record
	if len(data) > 8<<20 || json.Unmarshal([]byte(data), &r) != nil || r.Version != 3 || r.Owner != d.opts.OwnerID || !providerIDPattern.MatchString(r.ID) || r.ID != id {
		return errors.New("invalid private E2B journal")
	}
	if r.CredentialID != d.opts.credentialID() {
		return errors.New("E2B journal belongs to a different provider credential")
	}
	r.revision = rev
	if r.Provider.ID != "" && !d.owns(&r.Provider, r.ID) {
		return errors.New("E2B recovery provider ownership mismatch")
	}
	if err := validateRecovery(&r); err != nil {
		return err
	}
	switch r.Phase {
	case "creating", "running", "paused", "releasing", "deleting":
	default:
		return errors.New("invalid E2B recovery phase")
	}
	if (r.Phase == "running" || r.Phase == "paused" || r.Phase == "releasing") && (r.Provider.ID == "" || r.TrafficToken == "" || r.EnvdToken == "") {
		return errors.New("incomplete private E2B recovery credentials")
	}

	r.Provider.EnvdAccessToken, r.Provider.TrafficAccessToken = r.EnvdToken, r.TrafficToken
	// An interrupted create never completed gateway readiness. Retire it
	// rather than exposing a partially configured guest after restart.
	if r.Phase == "creating" {
		r.IncompleteCreate = true
		r.Phase = "deleting"
	}
	d.entries[r.ID] = &entry{record: r}
	return nil
}

func handle(r *record, status driver.Status) *driver.Handle {
	return &driver.Handle{ID: r.ID, Name: r.Provider.ID, CreatedAt: r.CreatedAt, Status: status}
}
