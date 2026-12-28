package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// A cursor is only a position. Resolve all grants again even when the boundary
// version was removed, and never include a grant or a reference in the key.
func pageStart(query attachments.SessionQuery) (attachments.Artifact, error) {
	var start attachments.Artifact
	switch query.Source {
	case attachments.SourceAll, attachments.SourceLocal, attachments.SourceShared, attachments.SourceReferenced:
	default:
		return start, attachments.ErrInvalidQuery
	}
	if query.Limit < 0 || query.Limit > 100 {
		return start, attachments.ErrInvalidQuery
	}
	if query.Cursor == "" {
		return start, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(query.Cursor)
	var ref attachments.FileRef
	if err != nil || json.Unmarshal(raw, &ref) != nil || ref.ID == "" || ref.Revision < 1 {
		return start, attachments.ErrInvalidQuery
	}
	return attachments.Artifact{ID: ref.ID, Revision: ref.Revision}, nil
}

func matchesSource(a attachments.Artifact, source attachments.ArtifactSourceFilter) bool {
	return source == attachments.SourceAll || source == attachments.SourceLocal && a.Local ||
		source == attachments.SourceShared && a.Shared || source == attachments.SourceReferenced && a.Referenced
}

// ReadablePage applies the same predicates and strict keyset order for HTTP and MCP.
// Filter before taking the limit so a hidden row cannot consume a page slot.
func (s serviceAdapter) ReadablePage(ctx context.Context, id string, query attachments.SessionQuery) ([]attachments.Artifact, string, error) {
	start, err := pageStart(query)
	if err != nil {
		return nil, "", err
	}
	rows, err := s.readable(ctx, id, query.Restricted)
	if err != nil {
		return nil, "", err
	}
	limit := query.Limit
	if limit == 0 {
		limit = 24
	}
	q := strings.ToLower(strings.TrimSpace(query.Q))
	items := make([]attachments.Artifact, 0, min(limit, len(rows)))
	for _, a := range rows {
		if compareVersions(a, start) <= 0 || !matchesSource(a, query.Source) ||
			q != "" && !strings.Contains(strings.ToLower(a.Name), q) && !strings.Contains(strings.ToLower(a.ID), q) {
			continue
		}
		if len(items) == limit {
			last := items[len(items)-1]
			key, err := json.Marshal(attachments.FileRef{ID: last.ID, Revision: last.Revision})
			return items, base64.RawURLEncoding.EncodeToString(key), err
		}
		items = append(items, a)
	}
	return items, "", nil
}
