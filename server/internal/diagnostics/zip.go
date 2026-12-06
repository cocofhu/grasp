package diagnostics

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"hash/crc32"
	"io"
	"path"
	"strings"
)

var ErrArchiveBudget = errors.New("diagnostic archive budget exhausted")

type archiveOutput struct {
	writer    io.Writer
	remaining int64
}

func (w *archiveOutput) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		return 0, errors.New("diagnostic ZIP exceeded its output limit")
	}
	n, err := w.writer.Write(data)
	w.remaining -= int64(n)
	return n, err
}

// Zip admits each member only after knowing its compressed size. Headers,
// the central directory, and the separately reserved final files count
// towards the same hard size limit.
type Zip struct {
	writer *zip.Writer
	total  int64
	limit  int64
	files  int
}

func NewZip(w io.Writer, limit int64) *Zip {
	return &Zip{writer: zip.NewWriter(&archiveOutput{writer: w, remaining: limit}), limit: limit, total: 128}
}

func (z *Zip) Add(name string, data []byte, reserve int64) error {
	if path.Clean(name) != name || strings.Contains(name, "\\") || strings.HasPrefix(name, "/") ||
		name == "." || name == ".." || strings.HasPrefix(name, "../") || len(name) > 240 {
		return errors.New("invalid diagnostic archive member")
	}
	// CreateRaw writes exact sizes and does not use a data descriptor.
	// 30 + 46 cover the local and central entries without extras.
	headerBytes := int64(30 + 46 + 2*len(name))
	if z.files >= 4000 || z.total+headerBytes+reserve > z.limit {
		return ErrArchiveBudget
	}
	var compressed bytes.Buffer
	compressor, err := flate.NewWriter(&compressed, flate.BestSpeed)
	if err != nil {
		return err
	}
	if _, err := compressor.Write(data); err != nil {
		_ = compressor.Close()
		return err
	}
	if err := compressor.Close(); err != nil {
		return err
	}
	payload, method := compressed.Bytes(), uint16(zip.Deflate)
	if len(payload) >= len(data) {
		payload, method = data, zip.Store
	}
	cost := headerBytes + int64(len(payload))
	if z.total+cost+reserve > z.limit {
		return ErrArchiveBudget
	}
	member, err := z.writer.CreateRaw(&zip.FileHeader{
		Name: name, Method: method, CRC32: crc32.ChecksumIEEE(data),
		CompressedSize64: uint64(len(payload)), UncompressedSize64: uint64(len(data)),
	})
	if err != nil {
		return err
	}
	if _, err := member.Write(payload); err != nil {
		return err
	}
	z.total += cost
	z.files++
	return nil
}

func (z *Zip) Close() error { return z.writer.Close() }
