package logging

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"backend/internal/provider"
)

const (
	diagnosticDir    = "/var/log/grasp/diag"
	maxDiagnosticRow = 64 << 10
)

// segmentWriter keeps disk IO off the logging caller. Each process owns a
// distinct stream so a restored or replaced guest cannot reuse an old cursor.
type segmentWriter struct {
	dir, stream string
	queue       chan []byte
	stop, done  chan struct{}
	once        sync.Once
	dropped     atomic.Uint64
	max, keep   int
	env         []string
}

func newSegmentWriter(dir string, max, keep int, env []string) (*segmentWriter, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	stream, err := os.MkdirTemp(dir, time.Now().UTC().Format("20060102T150405")+"-")
	if err != nil {
		return nil, err
	}
	w := &segmentWriter{
		dir: dir, stream: stream, queue: make(chan []byte, 128), stop: make(chan struct{}), done: make(chan struct{}),
		max: max, keep: keep, env: env,
	}
	go w.run()
	return w, nil
}

func (w *segmentWriter) Write(p []byte) (int, error) {
	if len(p) > maxDiagnosticRow {
		w.dropped.Add(1)
		return len(p), nil
	}
	select {
	case <-w.done:
		return len(p), nil
	default:
	}
	select {
	case w.queue <- append([]byte(nil), p...):
	default:
		w.dropped.Add(1)
	}
	return len(p), nil
}

func (w *segmentWriter) Close() {
	w.once.Do(func() { close(w.stop) })
	<-w.done
}

type segmentLine struct {
	At      string `json:"ts,omitempty"`
	Level   string `json:"level,omitempty"`
	Service string `json:"svc,omitempty"`
	Event   string `json:"event,omitempty"`
	CID     string `json:"cid,omitempty"`
	OID     string `json:"oid,omitempty"`
	SID     string `json:"sid,omitempty"`
	Via     string `json:"via,omitempty"`
	Message string `json:"msg,omitempty"`
	Error   string `json:"error,omitempty"`
	Dropped uint64 `json:"dropped,omitempty"`
}

func (w *segmentWriter) run() {
	defer close(w.done)
	var file *os.File
	defer func() {
		if file != nil {
			_ = file.Close()
		}
	}()
	seq, size, offset := 0, 0, int64(0)
	write := func(line segmentLine) error {
		data, err := json.Marshal(line)
		if err != nil {
			return err
		}
		data = append(data, '\n')
		if len(data) > maxDiagnosticRow {
			w.dropped.Add(1)
			return nil
		}
		if file == nil || size+len(data) > w.max {
			if file != nil {
				if err := file.Close(); err != nil {
					return err
				}
			}
			seq++
			f, err := os.OpenFile(filepath.Join(w.stream, fmt.Sprintf("%08d.jsonl", seq)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			file = f
			n, err := fmt.Fprintf(file, "{\"diag_segment\":%d,\"stream_offset\":%d}\n", seq, offset)
			if err != nil {
				return err
			}
			size = n
			w.prune()
		}
		n, err := file.Write(data)
		size += n
		offset += int64(n)
		return err
	}
	handle := func(raw []byte) bool {
		var line segmentLine
		err := json.Unmarshal(raw, &line)
		if err != nil {
			w.dropped.Add(1)
			return true
		}
		if lost := w.dropped.Swap(0); lost > 0 {
			err = write(segmentLine{At: time.Now().UTC().Format(time.RFC3339Nano), Level: "warn", Event: "diagnostic.rows_dropped", Dropped: lost})
		}
		if err == nil {
			line.Message, line.Error = provider.RedactDiagnostic(line.Message, w.env), provider.RedactDiagnostic(line.Error, w.env)
			err = write(line)
		}
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "diagnostic log spool unavailable")
		}
		return err == nil
	}
	for {
		select {
		case raw := <-w.queue:
			if !handle(raw) {
				return
			}
		case <-w.stop:
			for {
				select {
				case raw := <-w.queue:
					if !handle(raw) {
						return
					}
				default:
					return
				}
			}
		}
	}
}

func (w *segmentWriter) prune() {
	files, err := filepath.Glob(filepath.Join(w.dir, "*", "*.jsonl"))
	if err != nil || len(files) <= w.keep {
		return
	}
	sort.Strings(files)
	for _, name := range files[:len(files)-w.keep] {
		_ = os.Remove(name)
		_ = os.Remove(filepath.Dir(name)) // only succeeds after the last segment
	}
}
