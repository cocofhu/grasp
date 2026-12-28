package httpapi

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactcodes "github.com/cocofhu/grasp/plugins/artifact/api/errcodes"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/http/download"
)

const artifactDirectoryFallbackFolder = "folder"

// PackSessionArtifacts spools only products from this authorized conversation.
func (h Config) PackSessionArtifacts(c *gin.Context) {
	sessionID := c.Param("id")
	session, ok := h.Session(c, sessionID)
	if !ok {
		return
	}
	dirLabel := strings.TrimSpace(session.Title)
	if dirLabel == "" {
		dirLabel = sessionID
	}
	dirName := download.SanitizeDownloadFilename(dirLabel)
	if dirName == "" || dirName == artifactDirectoryFallbackFolder {
		dirName = download.SanitizeDownloadFilename(sessionID)
	}
	downloadName := dirName + "-artifacts.zip"

	// Spool the ZIP to a temporary file: memory remains bounded, and a missing
	// member can still return an error before sending a successful response.
	archive, err := os.CreateTemp("", "grasp-artifacts-*.zip")
	if err != nil {
		h.WriteError(c, apperr.Wrap(err, http.StatusServiceUnavailable, artifactcodes.ArtifactPackUnavailable, "The artifact archive could not be prepared", nil))
		return
	}
	defer func() { _ = archive.Close(); _ = os.Remove(archive.Name()) }()
	arts, err := h.Artifacts.ReadableArtifacts(c.Request.Context(), sessionID)
	arts = slices.DeleteFunc(arts, func(a attachments.Artifact) bool { return !a.Local })
	if err == nil {
		err = h.writeArtifactsZIP(c, archive, dirName, arts)
	}
	if err != nil {
		_ = c.Error(err)
		h.WriteError(c, apperr.New(http.StatusServiceUnavailable, artifactcodes.ArtifactPackUnavailable, "The artifact archive could not be prepared", nil))
		return
	}

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", download.ContentDispositionAttachment(downloadName))
	if _, err = archive.Seek(0, io.SeekStart); err != nil {
		_ = c.Error(err)
		c.Status(http.StatusInternalServerError)
		return
	}
	http.ServeContent(c.Writer, c.Request, downloadName, session.CreatedAt, archive)
}

func (h Config) writeArtifactsZIP(c *gin.Context, dest io.Writer, dir string, arts []attachments.Artifact) error {
	zw := zip.NewWriter(dest)
	used := make(zipEntries, len(arts))
	for _, a := range arts {
		if err := c.Request.Context().Err(); err != nil {
			_ = zw.Close()
			return err
		}
		file, err := h.Artifacts.OpenFile(c.Request.Context(), attachments.FileRef{ID: a.ID, Revision: a.Revision})
		if err != nil {
			_ = zw.Close()
			return err
		}
		entry := used.reserve(safeZipEntry(dir, a.Name))
		header := &zip.FileHeader{Name: entry, Method: zip.Deflate}
		kind := attachments.ArtifactKind(a.Kind)
		if kind == attachments.ArtifactKindVideo || kind == attachments.ArtifactKindAudio || kind == attachments.ArtifactKindImage || kind == attachments.ArtifactKindFile {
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

// zipEntries tracks final paths, including generated suffixes and fallback names.
// Each value is the next suffix to try when the same path is encountered again.
type zipEntries map[string]int

func (used zipEntries) reserve(base string) string {
	entry := base
	for used[entry] != 0 {
		entry = fmt.Sprintf("%s_%d", base, used[base])
		used[base]++
	}
	used[entry] = 1
	return entry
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
	dir := download.SanitizeDownloadFilename(dirName)
	if dir == "" || dir == artifactDirectoryFallbackFolder {
		dir = "session"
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
