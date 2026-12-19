package models

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	_ "github.com/cocofhu/grasp/internal/filestore" // registers file-backed payload serializers
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
)

// EnvEntry is one run-scoped sandbox OS environment variable (key/value + secret flag).
// Secret only affects API/UI read masking; the DB stores plaintext for runtime injection.
type EnvEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

// Workspace stores installation-wide settings.
type Workspace struct {
	ID          string `gorm:"primaryKey" json:"-"`
	Name        string `gorm:"size:191" json:"name"`
	Description string `json:"description"`
	// UnknownModelDisplayName is an optional workspace-level display alias for the
	// 「未知/未分桶」token bucket. Empty means use the default label. Does not
	// change persisted UsageByModel keys or merge with real model buckets.
	UnknownModelDisplayName string    `json:"unknownModelDisplayName,omitempty"`
	CreatedAt               time.Time `json:"createdAt"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

// TokenUsage is per-node-execution LLM token accounting (input/output/cache).
// A nil *TokenUsage means "not reported" (UI shows —); a non-nil value — even
// when every counter is 0 — means the provider explicitly reported usage.
type TokenUsage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// LedgerRecorded marks live usage already submitted per ACP operation.
	// It is process-local: persisted totals keep their existing JSON shape.
	LedgerRecorded bool `json:"-"`
}

// Total returns input+output+cacheRead+cacheWrite.
func (u TokenUsage) Total() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadTokens + u.CacheWriteTokens
}

// Valid rejects invalid measurements rather than turning them into apparent
// zero usage or allowing negative/overflowed counters to corrupt totals.
func (u TokenUsage) Valid() bool {
	var sum int64
	for _, value := range []int64{u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens} {
		if value < 0 || value > math.MaxInt64-sum {
			return false
		}
		sum += value
	}
	return true
}

// AddTokenUsage returns dst+src component-wise. nil sources are ignored; the
// first non-nil source establishes presence (including an all-zero report).
func AddTokenUsage(dst, src *TokenUsage) *TokenUsage {
	if src == nil {
		return dst
	}
	if dst == nil {
		cp := *src
		return &cp
	}
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheWriteTokens += src.CacheWriteTokens
	dst.LedgerRecorded = dst.LedgerRecorded && src.LedgerRecorded
	return dst
}

// CloneTokenUsage returns a shallow copy, or nil when src is nil.
func CloneTokenUsage(src *TokenUsage) *TokenUsage {
	if src == nil {
		return nil
	}
	cp := *src
	return &cp
}

// McpCall is one built-in MCP tool invocation captured during a node execution.
// Args/Result are truncated compact strings (debugging aid, not full fidelity).
type McpCall struct {
	At      string `json:"at"`
	Tool    string `json:"tool"`
	Args    string `json:"args,omitempty"`
	Result  string `json:"result,omitempty"`
	IsError bool   `json:"isError,omitempty"`
}

// Artifact is owned by a conversation. RunID identifies its MCP namespace.
type Artifact struct {
	ID        string       `gorm:"primaryKey" json:"id"`
	RunID     string       `gorm:"index" json:"runId"`
	NodeID    string       `json:"nodeId"`
	Name      string       `json:"name"`
	Kind      ArtifactKind `json:"kind"`
	SizeBytes int          `json:"sizeBytes"`
	Content   string       `gorm:"serializer:filetext" json:"-"`
	MimeType  string       `json:"mimeType,omitempty"`
	SHA256    string       `json:"sha256,omitempty"`
	SessionID string       `gorm:"index;size:191" json:"sessionId,omitempty"`
	TurnID    string       `gorm:"index;size:191" json:"-"`
	// Imported files require authenticated access to the owning session.
	PrivateFile bool      `json:"-"`
	PathRef     string    `gorm:"-" json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
	// UpdatedAt bumps on every Save upsert so clients can detect external edits
	// (ETag / concurrency banners) without a content hash round-trip.
	UpdatedAt time.Time `json:"updatedAt"`
	// Revision counts same-name overwrites (1 on first write).
	Revision int `json:"revision"`
	// RunTitle is populated by list queries using the session title (read-only).
	RunTitle string `gorm:"->;column:run_title" json:"runTitle,omitempty"`
}

// ArtifactVersion is a superseded Artifact.Content snapshot. One row per
// same-name overwrite; the live Artifact row is always the highest revision.
type ArtifactVersion struct {
	ID         uint   `gorm:"primaryKey" json:"-"`
	ArtifactID string `gorm:"index:idx_artver_art_rev,priority:1" json:"artifactId"`
	RunID      string `gorm:"index" json:"runId"`
	TurnID     string `gorm:"index;size:191" json:"-"`
	// NodeID is the node that wrote THIS version, not the one that replaced it.
	NodeID    string       `json:"nodeId"`
	Revision  int          `gorm:"index:idx_artver_art_rev,priority:2" json:"revision"`
	Kind      ArtifactKind `json:"kind"`
	SizeBytes int          `json:"sizeBytes"`
	Content   string       `gorm:"serializer:filetext" json:"-"`
	MimeType  string       `json:"mimeType,omitempty"`
	SHA256    string       `json:"sha256,omitempty"`
	PathRef   string       `gorm:"-" json:"-"`
	// CreatedAt is when this version was superseded (the old row's UpdatedAt).
	CreatedAt time.Time `json:"createdAt"`
}

const (
	// ContextCommandNew starts a new context in the current conversation.
	ContextCommandNew = "new"
	// ContextCommandCompact schedules compaction of the current context.
	ContextCommandCompact = "compact"
)

// ReactAnnotation is one precise reference a user attached to a chat turn.
// JSONPath (structured product field), Selector (visual DOM element), and/or
// Quote (paragraph excerpt from a text selection) may be set; Note carries the
// human's instruction for that spot. Truncated marks soft-capped quotes.
// URL is the page location.href at DOM pick time (SPA navigations).
// TagName / Text / OuterHTML describe a picked DOM element so the agent can
// tell repeated components apart; they are clipped when rendered.
type ReactAnnotation struct {
	JSONPath  string `json:"jsonPath,omitempty"`
	Selector  string `json:"selector,omitempty"`
	URL       string `json:"url,omitempty"`
	Label     string `json:"label,omitempty"`
	Note      string `json:"note,omitempty"`
	Quote     string `json:"quote,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	TagName   string `json:"tagName,omitempty"`
	Text      string `json:"text,omitempty"`
	OuterHTML string `json:"outerHTML,omitempty"`
}

// Match web PICK_TEXT_MAX / PICK_HTML_MAX; clients are not trusted to clip.
const (
	annotationTextMaxRunes = 120
	annotationHTMLMaxRunes = 1024
)

func clipRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func writePickContext(l lang.Tag, b *strings.Builder, a ReactAnnotation) {
	tag := strings.TrimSpace(a.TagName)
	text := clipRunes(strings.Join(strings.Fields(a.Text), " "), annotationTextMaxRunes)
	switch {
	case tag != "" && text != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickTagText, prompts.Args{"Tag": tag, "Text": text}))
	case tag != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickTag, prompts.Args{"Tag": tag}))
	case text != "":
		b.WriteString(prompts.Text(l, prompts.AnnotationPickText, prompts.Args{"Text": text}))
	}
	if html := strings.TrimSpace(a.OuterHTML); html != "" {
		html = clipRunes(strings.Join(strings.Fields(html), " "), annotationHTMLMaxRunes)
		fmt.Fprintf(b, "   HTML: %s\n", html)
	}
}

// NormalizePreviewPicks keeps only bounded DOM-pick fields from a preview chat.
func NormalizePreviewPicks(picks []ReactAnnotation, limit int) []ReactAnnotation {
	var out []ReactAnnotation
	for _, pick := range picks {
		selector := strings.TrimSpace(pick.Selector)
		if selector == "" {
			continue
		}
		out = append(out, ReactAnnotation{
			Selector:  clipRunes(selector, 1024),
			URL:       clipRunes(strings.TrimSpace(pick.URL), 2048),
			Label:     clipRunes(strings.TrimSpace(pick.Label), 1024),
			TagName:   clipRunes(strings.TrimSpace(pick.TagName), 32),
			Text:      clipRunes(strings.Join(strings.Fields(pick.Text), " "), annotationTextMaxRunes),
			OuterHTML: clipRunes(strings.TrimSpace(pick.OuterHTML), annotationHTMLMaxRunes),
		})
		if len(out) == limit {
			break
		}
	}
	return out
}

// RenderAnnotatedPrompt combines the display text and the Agent's pick
// context, in the Agent's language l.
func RenderAnnotatedPrompt(l lang.Tag, text string, anns []ReactAnnotation) string {
	block := RenderAnnotations(l, anns)
	if block == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return block + "\n" + prompts.Text(l, prompts.AnnotationApplyHint, nil)
	}
	return block + "\n" + text
}

// RenderAnnotations renders review annotations into a structured prompt block
// the agent can act on precisely, or "" when there are none.
func RenderAnnotations(l lang.Tag, anns []ReactAnnotation) string {
	if len(anns) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.AnnotationHeader, nil))
	for i, a := range anns {
		n := i + 1
		quote := strings.TrimSpace(a.Quote)
		ref := strings.TrimSpace(a.JSONPath)
		element := ref == ""
		kind := prompts.Text(l, prompts.AnnotationKindField, nil)
		if element {
			ref = strings.TrimSpace(a.Selector)
			kind = prompts.Text(l, prompts.AnnotationKindElement, nil)
		}
		label := strings.TrimSpace(a.Label)
		if label != "" {
			label = "(" + label + ")"
		}
		note := strings.TrimSpace(a.Note)
		if note == "" {
			note = prompts.Text(l, prompts.AnnotationNoteBelow, nil)
		}
		truncated := ""
		if a.Truncated {
			truncated = prompts.Text(l, prompts.AnnotationTruncated, nil)
		}
		if quote != "" && ref == "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationExcerpt, prompts.Args{"N": n, "Quote": quote}) + truncated)
			if label != "" {
				fmt.Fprintf(&b, " %s", label)
			}
			fmt.Fprintf(&b, " → %s\n", note)
			continue
		}
		if ref == "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationUnbound, prompts.Args{"N": n, "Label": label, "Note": note}))
			continue
		}
		if quote != "" {
			b.WriteString(prompts.Text(l, prompts.AnnotationBound, prompts.Args{"N": n, "Kind": kind, "Ref": ref, "Label": label, "Quote": quote}) + truncated)
			fmt.Fprintf(&b, " → %s\n", note)
		} else {
			fmt.Fprintf(&b, "%d. [%s] `%s`%s → %s\n", n, kind, ref, label, note)
		}
		if element {
			if pageURL := strings.TrimSpace(a.URL); pageURL != "" {
				b.WriteString(prompts.Text(l, prompts.AnnotationPageURL, prompts.Args{"URL": pageURL}))
			}
			writePickContext(l, &b, a)
		}
	}
	return b.String()
}

// ReactQuestion is one structured question the agent raised during
// clarification, rendered by the UI as a single/multi choice card.
type ReactQuestion struct {
	ID            string        `json:"id"`
	Prompt        string        `json:"prompt"`
	Options       []ReactOption `json:"options"`
	AllowMultiple bool          `json:"allowMultiple,omitempty"`
}

// ReactForm is one plaintext form the agent raised via ask_form (preflight).
type ReactForm struct {
	Title  string           `json:"title,omitempty"`
	Fields []ReactFormField `json:"fields"`
}

// ReactFormField is one input in a ReactForm. Type is text|url only (default text);
// passwords are ordinary plaintext — no password type / secret flag.
type ReactFormField struct {
	Name        string        `json:"name"`
	Label       string        `json:"label"`
	Type        FormFieldType `json:"type,omitempty"` // text|url
	Placeholder string        `json:"placeholder,omitempty"`
	Value       string        `json:"value,omitempty"`
	Required    bool          `json:"required,omitempty"`
	// Why is the hover reason (plan gap explanation); agents may send "why" or "reason".
	Why string `json:"why,omitempty"`
}

// ReactOption is one selectable answer of a ReactQuestion.
type ReactOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Recommended marks an Agent suggestion. Single-choice questions can
	// recommend one answer, and multiple-choice questions can recommend several.
	Recommended bool `json:"recommended,omitempty"`
	// DemoHtml is an optional self-contained HTML document (<!doctype html>…) for
	// UI/layout visual decisions. Rendered in the clarify card iframe preview.
	DemoHtml string `json:"demoHtml,omitempty"`
}

// Choice-summary prefixes emitted by the clarify UI (zh-CN + en) and
// FormatChoiceReply. Used to recognize a structured "我的选择" human turn.
const (
	ChoiceReplyPrefixZH = "我的选择:"
	ChoiceReplyPrefixEN = "My choices:"
)

// Skip-envelope first lines (zh-CN + en). Composer send while ask_question is
// unanswered wraps human.text as three lines: skip label / user-reply label /
// original body. Must not be treated as IsChoiceReply.
const (
	SkipReplyPrefixZH = "回答已跳过"
	SkipReplyPrefixEN = "Answers skipped"
)

// IsChoiceReply reports whether text is a structured choice-card summary
// (not free-text). Prefix match is exact at the start — same as the UI.
func IsChoiceReply(text string) bool {
	return strings.HasPrefix(text, ChoiceReplyPrefixZH) || strings.HasPrefix(text, ChoiceReplyPrefixEN)
}

// PromptImage is a chat/run attachment. New persistence uses Ref (blob:{id})
// with bytes in BlobStore; Data is base64 only on inbound requests and when
// hydrating for ACP wire format. Name is optional; when empty the Bridge falls
// back to attachment-N.ext.
type PromptImage struct {
	Data      string `json:"data,omitempty"`      // base64 (no data: prefix); cleared before DB write
	Ref       string `json:"ref,omitempty"`       // blob:{id} after externalization
	MimeType  string `json:"mimeType"`            // e.g. image/png or application/pdf
	Name      string `json:"name,omitempty"`      // original filename when known
	SizeBytes int64  `json:"sizeBytes,omitempty"` // decoded byte length when known
	// History is wire-only: an earlier turn's attachment re-sent so the
	// sandbox has it on disk again. Never set on persisted rows.
	History bool `json:"history,omitempty"`
}

// SteerItem is a mid-turn user input and the metadata of its delivered images.
type SteerItem struct {
	Text        string        `json:"text"`
	Attachments []PromptImage `json:"attachments,omitempty"`
}

// Sandbox tracks one durable project allocation across guest replacements.
type Sandbox struct {
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    *string `gorm:"size:64;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string  `gorm:"size:191" json:"-"`

	// The fingerprint identifies which Git credentials were installed.
	GitBindingsFingerprint string            `json:"-"`
	ID                     uint              `gorm:"primaryKey" json:"id"`
	Name                   string            `gorm:"size:191;uniqueIndex" json:"name"` // docker container name
	Profile                string            `json:"profile"`
	Purpose                SandboxPurpose    `json:"purpose"`
	Status                 SandboxStatus     `json:"status"` // pulling|creating|running|stopped|error
	StartState             SandboxStartState `gorm:"size:16;not null;default:''" json:"-"`
	Host                   string            `json:"-"`
	ACPPort                int               `json:"-"`
	CodeServerPort         int               `json:"-"`
	RepoURL                string            `json:"repoUrl,omitempty"`
	// Repos holds initial repository bindings for the default workspace.
	Repos []SessionRepo `gorm:"serializer:json" json:"-"`
	// Resource projections populate these from their owning session.
	RunID    string `gorm:"-" json:"-"`
	NodeID   string `gorm:"-" json:"-"`
	ThreadID string `gorm:"-" json:"-"`
	// PreviewArtifact is the pinned artifact in this Solo sandbox's run namespace.
	PreviewArtifact string `json:"-"`
	Token           string `json:"-"`

	// Error carries the startup failure reason when Status == "error".
	Error string `json:"error,omitempty"`
	// LastActiveAt advances on real work, not list/health polling. The idle
	// policy is the same for every purpose; only E2B sandboxes are idle-reclaimed.
	LastActiveAt *time.Time `gorm:"index" json:"lastActiveAt,omitempty"`
	// ModelActiveAt is when a model turn last ran or ended here, or when the
	// environment became ready. Idle reclaim and memory trim count from it;
	// pages, IDE, preview and terminal traffic never move it.
	ModelActiveAt *time.Time `json:"modelActiveAt,omitempty"`
	// RecoveryKind is "files" or "snapshot". RecoveryPoints are committed
	// archives; pending object deletions remain durable until they succeed.
	RecoveryKind SandboxRecoveryKind `json:"recoveryKind,omitempty"`
	// RecoveryPhase distinguishes an unfinished archive from a verified save
	// whose workload release must be retried idempotently after a restart.
	RecoveryPhase  SandboxRecoveryPhase   `json:"-"`
	RecoveryPoints []SandboxRecoveryPoint `gorm:"serializer:json" json:"-"`
	CleanupPending bool                   `gorm:"index;not null;default:false" json:"cleanupPending,omitempty"`
	DestroyAt      *time.Time             `gorm:"-" json:"destroyAt,omitempty"`
	CreatedAt      time.Time              `json:"createdAt"`
	UpdatedAt      time.Time              `json:"updatedAt"`
}

// SandboxRecoveryPoint is a successful workspace save. Deleting entries are
// never selected for restore; their keys remain until physical cleanup succeeds.
type SandboxRecoveryPoint struct {
	Store     string    `json:"store"`
	Key       string    `json:"key"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	Deleting  bool      `json:"deleting,omitempty"`
}

// SandboxLog is an archived snapshot of a sandbox container's stdout/stderr
// (docker logs), captured just before the container is torn down so the raw
// startup/exec output survives for post-mortem troubleshooting (e.g. a failed
// git clone). Keyed by container name.
type SandboxLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:191;uniqueIndex" json:"name"`   // docker container name
	Content   string    `gorm:"serializer:filetext" json:"content"` // captured docker logs (tail-capped)
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Setting is a single UI-editable platform knob (key/value), forming a DB
// override layer above the read-only config file. Value is a JSON-encoded
// scalar so ints/bools/strings share one table. Only a small fixed set of keys
// is used (platform scheduling params); see workspace.SettingsService.
type Setting struct {
	Key       string    `gorm:"primaryKey" json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// RunPreviewPort records a preview keyed by its chat MCP namespace.
type RunPreviewPort struct {
	ID          uint            `gorm:"primaryKey" json:"id"`
	RunID       string          `gorm:"index:idx_preview_run_node,unique" json:"runId"`
	NodeID      string          `gorm:"index:idx_preview_run_node,unique" json:"nodeId"`
	Kind        PreviewPortKind `gorm:"default:port" json:"kind"`
	Port        int             `json:"port"`
	ExternalURL string          `json:"externalUrl,omitempty"`
	Label       string          `json:"label,omitempty"`
	ProxyURL    string          `json:"proxyUrl"`
	SandboxName string          `json:"-"`
	// Host is the resolved upstream base the proxy dials, e.g.
	// "http://172.17.0.5:9090". Persisting it decouples the proxy read-path from
	// the co-located sandbox manager so the preview proxy can later be split into
	// a standalone service that only reads the DB (or a control-plane API).
	Host    string `json:"-"`
	Healthy bool   `json:"healthy"`
	// InjectorPort is the published upstream when it differs from the app port.
	InjectorPort int `json:"-"`
	// ExposeStrategy records the resolved preview exposure strategy (direct / subdomain / none).
	ExposeStrategy string `json:"-"`
	// ExposeKey is the unique opaque route key for inbound strategies (NULL when unused).
	ExposeKey *string `gorm:"size:191;uniqueIndex:idx_preview_expose_key" json:"-"`
	// KeepalivePID is the detached listener pid checked by DetachedListener
	// during registration.
	KeepalivePID int       `json:"keepalivePid,omitempty"`
	RegisteredAt time.Time `json:"registeredAt"`
}

// PreviewIssue stores user feedback for a conversation. Selector, port and
// screenshots are optional context captured from a preview.
type PreviewIssue struct {
	ID        string             `gorm:"primaryKey" json:"id"`
	RunID     string             `gorm:"index" json:"runId"`
	NodeID    string             `json:"nodeId"`
	Body      string             `json:"body"`
	Selector  string             `json:"selector,omitempty"`
	Port      int                `json:"port,omitempty"`
	Images    []PromptImage      `gorm:"serializer:filejson" json:"images,omitempty"`
	Status    PreviewIssueStatus `json:"status"` // open | resolved
	CreatedAt time.Time          `json:"createdAt"`
}

// AllModels lists all tables in their original migration order.
func AllModels(ledgerTables, workspaceChangeTables, shareTables, identityTables, sshKeyTables, credentialTables, modelconfigTables, repositoryTables, sandboxTables, soloTables []any) []any {
	return slices.Concat([]any{
		&Workspace{},
		&Artifact{}, &ArtifactVersion{}, &ArtifactDelivery{},
	}, sandboxTables, []any{
		&Setting{},
	}, identityTables, workspaceChangeTables, []any{
		&RunPreviewPort{}, &PreviewIssue{},
		&AuditEvent{},
	}, credentialTables, modelconfigTables, shareTables, []any{
		&NotificationRead{},
		&NotificationBaseline{},
	}, ledgerTables, repositoryTables, soloTables, []any{
		&ChatPendingTurn{},
		&ChatReceipt{},
	}, sshKeyTables)
}

// WorkspaceID is the primary key of the singleton workspace row.
const WorkspaceID = "default"

// DefaultWorkspaceName is the display name of a newly created workspace.
const DefaultWorkspaceName = "工作区"
