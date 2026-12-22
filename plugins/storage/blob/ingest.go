package blob

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/models"
)

// IngestPromptImages externalizes any image with inline Data into store,
// clears Data, and fills Ref / SizeBytes. Images that already have Ref are
// left alone (Data still stripped). Nil store with inline Data is an error.
func IngestPromptImages(ctx context.Context, store Store, images []models.PromptImage) ([]models.PromptImage, error) {
	if len(images) == 0 {
		return images, nil
	}
	out := make([]models.PromptImage, len(images))
	complete := false
	defer func() {
		if !complete {
			DiscardIngested(store, images, out)
		}
	}()
	for i, im := range images {
		out[i] = im
		if ref := strings.TrimSpace(im.Ref); ref != "" {
			if _, err := ParseRef(ref); err != nil {
				return nil, fmt.Errorf("image[%d]: %w", i, err)
			}
			out[i].Ref = ref
			out[i].Data = ""
			continue
		}
		data := strings.TrimSpace(im.Data)
		if data == "" {
			return nil, fmt.Errorf("image[%d]: missing data and ref", i)
		}
		if store == nil {
			return nil, fmt.Errorf("image[%d]: blob store not configured", i)
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("image[%d]: decode base64: %w", i, err)
		}
		ref, err := store.Put(ctx, bytes.NewReader(raw), Meta{
			MimeType: im.MimeType,
			Name:     im.Name,
		})
		if err != nil {
			return nil, fmt.Errorf("image[%d]: store: %w", i, err)
		}
		out[i].Ref = ref.String()
		out[i].Data = ""
		out[i].SizeBytes = int64(len(raw))
		if out[i].MimeType == "" {
			out[i].MimeType = "application/octet-stream"
		}
	}
	complete = true
	return out, nil
}

// ResolveForWire returns copies with Data loaded from store for ACP/LLM transport.
// History attachments are best-effort: one that can no longer be read is
// dropped instead of failing the turn.
func ResolveForWire(ctx context.Context, store Store, images []models.PromptImage) ([]models.PromptImage, error) {
	if len(images) == 0 {
		return images, nil
	}
	out := make([]models.PromptImage, 0, len(images))
	for i, im := range images {
		ref := strings.TrimSpace(im.Ref)
		if ref == "" {
			continue
		}
		resolved, err := resolveOne(ctx, store, ref, im)
		if err != nil {
			if im.History {
				continue
			}
			return nil, fmt.Errorf("image[%d]: %w", i, err)
		}
		out = append(out, resolved)
	}
	return out, nil
}

func resolveOne(ctx context.Context, store Store, ref string, im models.PromptImage) (models.PromptImage, error) {
	if store == nil {
		return models.PromptImage{}, fmt.Errorf("blob store not configured to resolve %s", ref)
	}
	parsed, err := ParseRef(ref)
	if err != nil {
		return models.PromptImage{}, err
	}
	rc, meta, err := store.Open(ctx, parsed)
	if err != nil {
		return models.PromptImage{}, fmt.Errorf("open %s: %w", ref, err)
	}
	raw, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return models.PromptImage{}, fmt.Errorf("read %s: %w", ref, err)
	}
	mime := im.MimeType
	if mime == "" {
		mime = meta.MimeType
	}
	name := im.Name
	if name == "" {
		name = meta.Name
	}
	return models.PromptImage{
		Data:      base64.StdEncoding.EncodeToString(raw),
		MimeType:  mime,
		Name:      name,
		Ref:       ref,
		SizeBytes: int64(len(raw)),
		History:   im.History,
	}, nil
}

// DiscardIngested removes only fresh uploads from a known losing admission.
// A reference supplied by the caller may already belong to another message.
func DiscardIngested(store Store, input, stored []models.PromptImage) {
	if store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i, im := range stored {
		if i >= len(input) || strings.TrimSpace(input[i].Ref) != "" || im.Ref == "" {
			continue
		}
		ref, err := ParseRef(im.Ref)
		if err == nil {
			err = store.Delete(ctx, ref)
		}
		if err != nil {
			log.Warn().Err(err).Msg("discarding unused inline attachment")
		}
	}
}
