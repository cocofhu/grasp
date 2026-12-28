package app

import (
	"cmp"
	"context"
	"maps"
	"slices"

	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type sources struct {
	from   string
	handle string
}

// The immutable key is shared by direct grants and user-selected references.
// References are read from their original publication, never copied on grant.
func (s serviceAdapter) incoming(ctx context.Context, id string, only *attachments.FileRef, includeReferences bool) ([]attachments.Artifact, error) {
	sessions, err := s.participants(ctx, id)
	if err != nil {
		return nil, err
	}
	target := sessions[id]
	if target.ID == "" || target.ProjectID == "" || target.WorkspaceDeleted {
		return nil, nil
	}
	access, err := s.sources(ctx, target, only, includeReferences)
	if err != nil {
		return nil, err
	}
	refs := slices.SortedFunc(maps.Keys(access), func(a, b attachments.FileRef) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Revision, b.Revision))
	})
	var rows []attachments.Artifact
	// Bound both the composite version keys and the participant lookup.
	for batch := range slices.Chunk(refs, 400) {
		items, err := s.authorizedVersions(ctx, target, batch, access)
		if err != nil {
			return nil, err
		}
		rows = append(rows, items...)
	}
	return rows, nil
}

func (s serviceAdapter) sources(ctx context.Context, target conversationapi.Session, only *attachments.FileRef, includeReferences bool) (map[attachments.FileRef]sources, error) {
	id := target.ID
	var grants []artifactschema.ArtifactShare
	ids, err := s.store.groupIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	query := s.store.db.For(ctx).WithContext(ctx).Where("target_session_id IN ? AND tenant_id = ?", ids, target.TenantID)
	if only != nil {
		query = query.Where("artifact_id = ? AND revision = ?", only.ID, only.Revision)
	}
	if err := query.Find(&grants).Error; err != nil {
		return nil, err
	}
	access := make(map[attachments.FileRef]sources)
	for _, grant := range grants {
		ref := attachments.FileRef{ID: grant.ArtifactID, Revision: grant.Revision}
		if only == nil || *only == ref {
			access[ref] = sources{from: grant.SessionID}
		}
	}
	if !includeReferences {
		return access, nil
	}
	pins, err := s.pins.ArtifactReferences(ctx, id, target.ContextID)
	if err != nil {
		return nil, err
	}
	for ref, handle := range pins {
		if only != nil && *only != ref {
			continue
		}
		value := access[ref]
		value.handle = handle
		access[ref] = value
	}
	return access, nil
}

func (s serviceAdapter) authorizedVersions(ctx context.Context, target conversationapi.Session, refs []attachments.FileRef, access map[attachments.FileRef]sources) ([]attachments.Artifact, error) {
	versions, err := s.store.versionBatch(ctx, refs)
	if err != nil {
		return nil, err
	}
	var rows []attachments.Artifact
	var ids []string
	for _, ref := range refs {
		row, ok := versions[ref]
		if !ok {
			continue
		}
		a := ToArtifact(row)
		a.Shared = access[ref].from != "" && access[ref].from == a.SessionID
		a.Ref = access[ref].handle
		a.Referenced = a.Ref != ""
		if a.Shared || a.Referenced {
			rows = append(rows, a)
			ids = append(ids, a.SessionID)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	owners, err := s.participants(ctx, ids...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(a attachments.Artifact) bool {
		if a.SessionID == target.ID {
			return !a.Referenced
		}
		return !peers(owners[a.SessionID], target)
	}), nil
}

// ReadableArtifacts supplies the complete snapshot used for drawer tabs and unread counts.
// Keep explicit references and personal catalog operations scoped to the origin.
func (s serviceAdapter) ReadableArtifacts(ctx context.Context, id string) ([]attachments.Artifact, error) {
	return s.readable(ctx, id, attachments.SessionQuery{IncludeReferences: true})
}

func (s serviceAdapter) readable(ctx context.Context, id string, query attachments.SessionQuery) ([]attachments.Artifact, error) {
	local, err := s.groupFiles(ctx, id, query.Restricted)
	if err != nil {
		return nil, err
	}
	heads := make(map[attachments.FileRef]int, len(local))
	for i, a := range local {
		local[i].Local = true
		heads[attachments.FileRef{ID: a.ID, Revision: a.Revision}] = i
	}
	if !query.Restricted {
		incoming, err := s.incoming(ctx, id, nil, query.IncludeReferences)
		if err != nil {
			return nil, err
		}
		for _, a := range incoming {
			if i, ok := heads[attachments.FileRef{ID: a.ID, Revision: a.Revision}]; ok {
				local[i].Ref, local[i].Referenced = a.Ref, a.Referenced
			} else {
				local = append(local, a)
			}
		}
	}
	slices.SortFunc(local, compareVersions)
	return local, nil
}

func compareVersions(a, b attachments.Artifact) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Revision, b.Revision))
}

// readableVersion checks the session on each request. Callers must use this
// exact revision when opening the payload, even if it was live at lookup.
func (s serviceAdapter) readableVersion(ctx context.Context, id string, ref attachments.FileRef) (attachments.Artifact, error) {
	if id == "" || ref.ID == "" || ref.Revision <= 0 {
		return attachments.Artifact{}, attachments.ErrNotFound
	}
	owner, ok, err := s.ArtifactSession(ctx, ref.ID)
	if err != nil {
		return attachments.Artifact{}, err
	}
	if !ok {
		return attachments.Artifact{}, attachments.ErrNotFound
	}
	local, err := s.store.sameGroup(ctx, id, owner)
	if err != nil {
		return attachments.Artifact{}, err
	}
	if local {
		a, err := s.store.versionMetadata(ctx, ref)
		item := ToArtifact(a)
		item.Local = true
		return item, err
	}
	rows, err := s.incoming(ctx, id, &ref, true)
	if err != nil {
		return attachments.Artifact{}, err
	}
	if len(rows) != 1 {
		return attachments.Artifact{}, attachments.ErrNotFound
	}
	return rows[0], nil
}

// CanGetArtifact keeps ID-based reads separate from a saved reference.
// The caller resolves the exact handle first. For a foreign version, check
// that the requested source still grants access in the current context.
func (s serviceAdapter) CanGetArtifact(ctx context.Context, sessionID string, ref attachments.FileRef, byReference bool) error {
	a, err := s.readableVersion(ctx, sessionID, ref)
	if err != nil {
		return err
	}
	if a.Local || byReference && a.Referenced || !byReference && a.Shared {
		return nil
	}
	return attachments.ErrNotFound
}

// OpenSessionFile is the shared authorization boundary for ID-based reads.
// A revision is mandatory so a read can never follow the producer's head.
func (s serviceAdapter) OpenSessionFile(ctx context.Context, id string, ref attachments.FileRef) (attachments.File, error) {
	if _, err := s.readableVersion(ctx, id, ref); err != nil {
		return attachments.File{}, err
	}
	return s.OpenFile(ctx, ref)
}

// A workspace has one artifact collection. Only explicit web shares cross
// checkouts. A missing or detached workspace falls back to the caller alone.
func (s *ArtifactService) groupIDs(ctx context.Context, id string) ([]string, error) {
	rows, err := s.groups.ChatGroup(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []string{id}, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}

func (s *ArtifactService) sameGroup(ctx context.Context, id, owner string) (bool, error) {
	if owner == "" || id == "" {
		return false, nil
	}
	if id == owner {
		return true, nil
	}
	ids, err := s.groupIDs(ctx, id)
	return slices.Contains(ids, owner), err
}

// LocalArtifact excludes externally shared versions and attached references.
func (s serviceAdapter) LocalArtifact(ctx context.Context, id, file string) (bool, error) {
	owner, found, err := s.ArtifactSession(ctx, file)
	if !found || err != nil {
		return false, err
	}
	return s.store.sameGroup(ctx, id, owner)
}

func (s serviceAdapter) groupFiles(ctx context.Context, id string, restricted bool) ([]attachments.Artifact, error) {
	if restricted {
		return s.BySession(ctx, id)
	}
	ids, err := s.store.groupIDs(ctx, id)
	if err != nil {
		return nil, err
	}
	var rows []artifactschema.Artifact
	err = s.store.db.For(ctx).WithContext(ctx).Where("session_id IN ?", ids).Omit("Content", "SessionTitle").Order("created_at, id").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return artifacts(rows), nil
}
