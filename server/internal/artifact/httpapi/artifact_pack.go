package httpapi

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/cocofhu/grasp/internal/textutil"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"

	"github.com/gin-gonic/gin"
)

const artifactDirectoryFallbackFolder = "folder"

// PackRunArtifacts streams a zip of every artifact belonging to the run.
// GET /api/runs/:id/artifacts/pack — session auth; 404 when the run is missing.
func (h *artifactRoutes) PackRunArtifacts(c *gin.Context) {
	runID := c.Param("id")
	run, ok := h.Run(runID)
	if !ok {
		h.WriteError(c, h.RunNotFound)
		return
	}

	dirLabel := strings.TrimSpace(run.Title)
	if dirLabel == "" {
		dirLabel = runID
	}
	dirName := textutil.SanitizeDownloadFilename(dirLabel)
	if dirName == "" || dirName == artifactDirectoryFallbackFolder {
		dirName = textutil.SanitizeDownloadFilename(runID)
	}
	downloadName := dirName + "-artifacts.zip"

	// Spool the ZIP to a temporary file: memory remains bounded, and a missing
	// member can still return an error before sending a successful response.
	archive, err := os.CreateTemp("", "grasp-artifacts-*.zip")
	if err != nil {
		h.WritePublicError(c, apperr.Wrap(err, http.StatusServiceUnavailable, apperr.ArtifactPackUnavailable, "The artifact archive could not be prepared", nil), nil)
		return
	}
	defer func() { _ = archive.Close(); _ = os.Remove(archive.Name()) }()
	arts := h.Artifacts().ByRun(c.Request.Context(), runID)
	err = h.writeRunArtifactsZIP(c, archive, dirName, arts)
	if err != nil {
		_ = c.Error(err)
		h.WritePublicError(c, apperr.New(http.StatusServiceUnavailable, apperr.ArtifactPackUnavailable, "The artifact archive could not be prepared", nil), nil)
		return
	}

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", h.Attachment(downloadName))
	if _, err = archive.Seek(0, io.SeekStart); err != nil {
		_ = c.Error(err)
		c.Status(http.StatusInternalServerError)
		return
	}
	http.ServeContent(c.Writer, c.Request, downloadName, run.StartedAt, archive)
}

func (h *artifactRoutes) writeRunArtifactsZIP(c *gin.Context, dest io.Writer, dir string, arts []api.Artifact) error {
	zw := zip.NewWriter(dest)
	used := map[string]int{}
	for _, a := range arts {
		if err := c.Request.Context().Err(); err != nil {
			_ = zw.Close()
			return err
		}
		file, err := h.Artifacts().OpenFile(c.Request.Context(), api.FileRef{ID: a.ID, Revision: a.Revision})
		if err != nil {
			_ = zw.Close()
			return err
		}
		base := zipMemberBaseName(a.Name)
		name := base
		if used[base] > 0 {
			name = fmt.Sprintf("%s_%d", base, used[base])
		}
		used[base]++
		header := &zip.FileHeader{Name: safeZipEntry(dir, name), Method: zip.Deflate}
		kind := models.ArtifactKind(a.Kind)
		if kind == models.ArtifactKindVideo || kind == models.ArtifactKindAudio || kind == models.ArtifactKindImage || kind == models.ArtifactKindFile {
			header.Method = zip.Store
		}
		member, err := zw.CreateHeader(header)
		if err == nil {
			_, err = io.Copy(member, file.Reader)
		}
		closeErr := file.Reader.Close()
		if err != nil {
			_ = zw.Close()
			return err
		}
		if closeErr != nil {
			_ = zw.Close()
			return closeErr
		}
	}
	return zw.Close()
}

// zipMemberBaseName keeps the artifact basename (incl. extension) but strips
// directory components and null bytes so zip paths cannot escape the root dir.
func zipMemberBaseName(raw string) string {
	cleaned := strings.ReplaceAll(raw, "\\", "/")
	cleaned = strings.ReplaceAll(cleaned, "\x00", "_")
	base := path.Base(cleaned)
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		return "artifact"
	}
	base = strings.ReplaceAll(base, "/", "_")
	return base
}

func safeZipEntry(dirName, fileName string) string {
	dir := textutil.SanitizeDownloadFilename(dirName)
	if dir == "" || dir == artifactDirectoryFallbackFolder {
		dir = "run"
	}
	file := zipMemberBaseName(fileName)
	entry := path.Join(dir, file)
	entry = path.Clean("/" + entry)
	entry = strings.TrimPrefix(entry, "/")
	if entry == "" || entry == "." || strings.Contains(entry, "..") {
		return path.Join(dir, "artifact")
	}
	if !strings.HasPrefix(entry, dir+"/") {
		return path.Join(dir, "artifact")
	}
	return entry
}
