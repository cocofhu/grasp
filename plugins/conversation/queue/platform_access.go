package turnqueue

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

var ErrPlatformAccess = errors.New("platform access denied")

const platformLifetime = 5 * time.Minute

type PlatformTarget = turnqueueschema.PlatformTarget
type PlatformSubject = turnqueueschema.PlatformSubject
type PlatformBinding = turnqueueschema.PlatformBinding
type PlatformGrant turnqueueschema.PlatformGrant

func validTarget(t PlatformTarget) bool {
	for _, value := range []string{t.TenantID, t.PoolID, t.InstanceID, t.Generation, t.WorkerGeneration, t.SessionID, t.ChatID, t.TurnID, t.OperationID} {
		if value == "" || value != strings.TrimSpace(value) || strings.ContainsAny(value, "\x00\r\n") {
			return false
		}
	}
	return true
}

// PlatformTurn is taken from the original dispatch checkpoint. Claim and
// epoch fence only issuance. A replacement observer never mints a new token.
type PlatformTurn struct {
	SessionID, TurnID, WorkerGeneration, Claim string
	Epoch                                      int64
}

type PlatformLookup func(context.Context, string, string, string) (PlatformBinding, error)
type PlatformAccess struct {
	connection func(context.Context) (*gorm.DB, string)
	lookup     PlatformLookup
}

func NewPlatformAccess(db *gorm.DB, lookup PlatformLookup) *PlatformAccess {
	pool := database.NewHandle(db)
	// Always derive the installation from the same scoped connection that
	// will read the execution, including within a caller's transaction.
	return &PlatformAccess{lookup: lookup, connection: func(ctx context.Context) (*gorm.DB, string) {
		tx := pool.For(ctx)
		if tx == nil || tx.Error != nil {
			return nil, ""
		}
		return tx.WithContext(ctx), database.TenantID(tx)
	}}
}

// RunnerToken keeps the bearer out of JSON, diagnostics and operation records.
// Only the private delivery to the original Runner needs the plaintext.
type RunnerToken struct{ raw string }

func (t RunnerToken) ForRunner() string { return t.raw }
func (RunnerToken) String() string      { return "[redacted]" }
func (RunnerToken) GoString() string    { return "[redacted]" }

// Issue can release the token only after the original execution commits.
func (a *PlatformAccess) Issue(ctx context.Context, turn PlatformTurn, tools []string) (RunnerToken, error) {
	var token RunnerToken
	if database.InTransaction(ctx) || len(tools) == 0 || turn.Epoch <= 0 || turn.Claim == "" {
		return token, ErrPlatformAccess
	}
	binding, err := a.resolve(ctx, turn)
	if err != nil {
		return token, ErrPlatformAccess
	}
	err = a.lock(ctx, turn, func(tx *gorm.DB, row *turnqueueschema.ChatExecution, now int64) error {
		grant := (*PlatformGrant)(&row.PlatformGrant)
		var err error
		token, err = grant.issue(binding, tools, now)
		if err != nil {
			return err
		}
		return requireRows(execution(tx, turn.SessionID).Where("turn_id = ? AND claim = ? AND epoch = ?", turn.TurnID, turn.Claim, turn.Epoch).
			Select("PlatformDigest", "PlatformExpiresAt", "PlatformBinding").UpdateColumns(row), 1)
	})
	if err != nil {
		return RunnerToken{}, err
	}
	return token, nil
}

func (a *PlatformAccess) resolve(ctx context.Context, t PlatformTurn) (PlatformBinding, error) {
	var empty PlatformBinding
	if a == nil || a.lookup == nil || ctx.Err() != nil || t.SessionID == "" || t.TurnID == "" || t.WorkerGeneration == "" {
		return empty, ErrPlatformAccess
	}
	db, installation := a.connection(ctx)
	if db == nil {
		return empty, ErrPlatformAccess
	}
	b, err := a.lookup(ctx, t.SessionID, t.TurnID, t.WorkerGeneration)
	target, subject := b.Target, b.Subject
	if err != nil || !validTarget(target) || target.TenantID != installation || target.SessionID != t.SessionID ||
		target.TurnID != t.TurnID || target.WorkerGeneration != t.WorkerGeneration || subject.UserID == "" || subject.ProjectID == "" || subject.SandboxID == 0 || subject.AgentName == "" {
		return empty, ErrPlatformAccess
	}
	if actor, ok := tenant.From(ctx); ok && actor.Subject != subject.UserID {
		return empty, ErrPlatformAccess
	}
	return b, nil
}

// BindCall resolves a bearer against the stored operation before any
// external inspection. A delayed request cannot acquire a newer turn's scope.
func (a *PlatformAccess) BindCall(ctx context.Context, id, bearer string) (context.Context, *grantsapi.AgentCapabilities, error) {
	if a == nil || a.lookup == nil || id == "" || bearer == "" || ctx.Err() != nil {
		return ctx, nil, ErrPlatformAccess
	}
	db, _ := a.connection(ctx)
	if db == nil {
		return ctx, nil, ErrPlatformAccess
	}
	var old turnqueueschema.ChatExecution
	digest := sha256.Sum256([]byte(bearer))
	if execution(db, id).Take(&old).Error != nil || old.PlatformBinding == nil ||
		subtle.ConstantTimeCompare(digest[:], old.PlatformDigest) != 1 {
		return ctx, nil, ErrPlatformAccess
	}
	target := old.PlatformBinding.Target
	// The URL is only an indexed lookup hint. The digest-matched grant owns
	// the session and Chat. Never resolve membership for a mismatched hint.
	if target.SessionID != id || target.TurnID != old.TurnID {
		return ctx, nil, ErrPlatformAccess
	}
	turn := PlatformTurn{SessionID: target.SessionID, TurnID: target.TurnID, WorkerGeneration: target.WorkerGeneration}
	current, err := a.resolve(ctx, turn)
	if err != nil || current.Target != target {
		return ctx, nil, ErrPlatformAccess
	}
	var caps *grantsapi.AgentCapabilities
	err = a.lock(ctx, turn, func(_ *gorm.DB, row *turnqueueschema.ChatExecution, now int64) error {
		var err error
		caps, err = (*PlatformGrant)(&row.PlatformGrant).capabilities(current, digest, now)
		return err
	})
	if err != nil {
		return ctx, nil, ErrPlatformAccess
	}
	pin := platformCall{access: a, target: target, digest: digest}
	return context.WithValue(ctx, platformCallKey{}, pin), caps, nil
}

type platformCallKey struct{}
type platformCall struct {
	access *PlatformAccess
	target PlatformTarget
	digest [sha256.Size]byte
}

// HandoffOrigin captures only the identity of the verified operation. A
// forwarded admission must never store or send the Runner bearer to a peer.
func HandoffOrigin(ctx context.Context) (PlatformTarget, bool) {
	pin, ok := ctx.Value(platformCallKey{}).(platformCall)
	return pin.target, ok
}

// CheckHandoff locks the source execution from inside the recipient FIFO
// transaction. A grant can only be issued once for an operation. Cancellation
// clears its digest, even when the execution record is retained for recovery.
func (a *PlatformAccess) CheckHandoff(ctx context.Context, origin PlatformTarget, subject PlatformSubject, files bool) error {
	if a == nil || !database.InTransaction(ctx) || !validTarget(origin) {
		return ErrPlatformAccess
	}
	_, installation := a.connection(ctx)
	if installation != origin.TenantID {
		return ErrPlatformAccess
	}
	return a.lock(ctx, PlatformTurn{SessionID: origin.SessionID, TurnID: origin.TurnID}, func(_ *gorm.DB, row *turnqueueschema.ChatExecution, now int64) error {
		grant := row.PlatformBinding
		if grant == nil || grant.Target != origin || grant.Subject != subject || len(row.PlatformDigest) != sha256.Size || row.PlatformExpiresAt <= now {
			return ErrPlatformAccess
		}
		caps := &grantsapi.AgentCapabilities{Tools: grant.Tools}
		if !caps.HasTool(grantsapi.ToolAgentHandoff) || files && !caps.HasTool(grantsapi.ToolShareArtifact) {
			return ErrPlatformAccess
		}
		return nil
	})
}

// CheckPlatformCall fences a slow tool before it writes a reply or publishes
// a handoff. Non-MCP operations use their own admission checks. Only the
// original digest is needed here, including inside a caller's transaction.
func CheckPlatformCall(ctx context.Context, id, turn string) error {
	pin, ok := ctx.Value(platformCallKey{}).(platformCall)
	if !ok {
		return nil
	}
	if pin.target.SessionID != id || turn != "" && pin.target.TurnID != turn {
		return ErrPlatformAccess
	}
	t := PlatformTurn{SessionID: id, TurnID: pin.target.TurnID}
	return pin.access.lock(ctx, t, func(_ *gorm.DB, row *turnqueueschema.ChatExecution, now int64) error {
		if row.PlatformBinding == nil || row.PlatformBinding.Target != pin.target || row.PlatformExpiresAt <= now ||
			subtle.ConstantTimeCompare(row.PlatformDigest, pin.digest[:]) != 1 {
			return ErrPlatformAccess
		}
		return nil
	})
}

func (a *PlatformAccess) Authorize(ctx context.Context, id, bearer, tool string) error {
	_, caps, err := a.BindCall(ctx, id, bearer)
	if err != nil || !caps.HasTool(tool) {
		return ErrPlatformAccess
	}
	return nil
}

// Keep the FIFO-before-execution lock order of verifyActivation. Check the
// clock after both locks, including when the previous owner just retired.
func (a *PlatformAccess) lock(ctx context.Context, t PlatformTurn, visit func(*gorm.DB, *turnqueueschema.ChatExecution, int64) error) error {
	check := func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}
		claim, err := readHeadClaim(tx.Clauses(lock), t.SessionID, t.TurnID)
		if err != nil || t.Claim != "" && claim != t.Claim {
			return ErrPlatformAccess
		}
		var row turnqueueschema.ChatExecution
		if err := execution(tx.Clauses(lock), t.SessionID).Where("turn_id = ? AND claim = ?", t.TurnID, claim).Take(&row).Error; err != nil {
			return ErrPlatformAccess
		}
		if t.Epoch != 0 && row.Epoch != t.Epoch {
			return ErrPlatformAccess
		}
		if t.Claim != "" {
			var head turnqueueschema.ChatPendingTurn
			if err := tx.Select("payload").Where("session_id = ? AND id = ?", t.SessionID, t.TurnID).Take(&head).Error; err != nil || !platformCheckpoint(head.Payload, t.WorkerGeneration) {
				return ErrPlatformAccess
			}
		}
		now, err := databaseMillis(tx)
		if err != nil || row.ExpiresAt <= now {
			return ErrPlatformAccess
		}
		return visit(tx, &row, now)
	}
	db, _ := a.connection(ctx)
	if db == nil {
		return ErrPlatformAccess
	}
	if database.InTransaction(ctx) {
		return check(db)
	}
	return db.Transaction(check)
}

// The queue owner has already verified the claim and turn on this payload.
func platformCheckpoint(payload []byte, worker string) bool {
	var head struct {
		WorkerGeneration          string
		Preparing, CancelOnResume bool
		PendingResult             json.RawMessage
	}
	return json.Unmarshal(payload, &head) == nil && head.WorkerGeneration == worker && worker != "" &&
		!head.Preparing && !head.CancelOnResume && len(head.PendingResult) == 0
}

// Retain the binding until the head leaves the FIFO. This fences a delayed
// issuer even if cancellation happened after the dispatch checkpoint.
func revokePlatform(tx *gorm.DB, id, turn string) error {
	return execution(tx, id).Where("turn_id = ? AND platform_digest IS NOT NULL", turn).
		Updates(map[string]any{"platform_digest": nil, "platform_expires_at": 0}).Error
}

func (g *PlatformGrant) issue(binding PlatformBinding, tools []string, now int64) (RunnerToken, error) {
	if g.PlatformBinding != nil || len(g.PlatformDigest) != 0 || g.PlatformExpiresAt != 0 || len(tools) == 0 {
		return RunnerToken{}, ErrPlatformAccess
	}
	allowed := &grantsapi.AgentCapabilities{Tools: binding.Tools}
	for _, name := range tools {
		if !allowed.HasTool(name) {
			return RunnerToken{}, ErrPlatformAccess
		}
	}
	binding.Tools = slices.Clone(tools)
	slices.Sort(binding.Tools)
	binding.Tools = slices.Compact(binding.Tools)
	token := RunnerToken{raw: rand.Text() + rand.Text()}
	digest := sha256.Sum256([]byte(token.raw))
	g.PlatformDigest = digest[:]
	g.PlatformExpiresAt = now + platformLifetime.Milliseconds()
	g.PlatformBinding = &binding
	return token, nil
}

func (g *PlatformGrant) capabilities(current PlatformBinding, digest [sha256.Size]byte, now int64) (*grantsapi.AgentCapabilities, error) {
	saved := g.PlatformBinding
	if saved == nil || saved.Target != current.Target || saved.Subject != current.Subject ||
		g.PlatformExpiresAt <= now || subtle.ConstantTimeCompare(digest[:], g.PlatformDigest) != 1 {
		return nil, ErrPlatformAccess
	}
	caps := &grantsapi.AgentCapabilities{}
	for _, name := range saved.Tools {
		if grantsapi.IsGrantable(name) && slices.Contains(current.Tools, name) {
			caps.Tools = append(caps.Tools, name)
		}
	}
	return caps, nil
}
