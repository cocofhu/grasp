package link

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"math"
	"net/http"
	"strconv"
	"strings"
)

type inputPhase uint8

const (
	requestHeader inputPhase = iota
	chunkSize
	chunkEnd
	chunkTrailers
	webSocketFrames
)

// Session and Turn both upgrade from HTTP/1.1 to WebSocket. Track only
// client framing, leaving body bytes, masks and operation IDs intact.
type sessionInput struct {
	phase     inputPhase
	header    []byte
	remaining uint64

	frame     [10]byte
	used      int
	finalData bool
}

// next ends a span where the HTTP handler can start or ReadMessage can
// deliver a complete command. A relay write can contain any number of spans.
func (s *sessionInput) next(p []byte) (int, bool, error) {
	offset := 0
	for offset < len(p) {
		if s.remaining > 0 {
			n := min(s.remaining, uint64(len(p)-offset))
			if n > math.MaxInt {
				return 0, false, ErrService
			}
			offset += int(n)
			s.remaining -= n
			if s.remaining == 0 && s.finalData {
				s.finalData = false
				return offset, true, nil
			}
			continue
		}
		if s.phase == webSocketFrames {
			n, err := s.frameHeader(p[offset:])
			if err != nil {
				return 0, false, err
			}
			offset += n
			continue
		}
		n, admit, err := s.httpLine(p[offset:])
		offset += n
		if err != nil || admit {
			return offset, admit, err
		}
	}
	return offset, false, nil
}

func (s *sessionInput) httpLine(p []byte) (int, bool, error) {
	n := bytes.IndexByte(p, '\n') + 1
	complete := n != 0
	if !complete {
		n = len(p)
	}
	if len(s.header)+n > http.DefaultMaxHeaderBytes {
		return 0, false, ErrService
	}
	s.header = append(s.header, p[:n]...)
	if !complete {
		return n, false, nil
	}
	if s.phase == chunkEnd || s.phase == chunkSize {
		line := s.header
		s.header = nil
		return n, false, s.chunkLine(line)
	}
	if !bytes.HasSuffix(s.header, []byte("\n\r\n")) && !bytes.HasSuffix(s.header, []byte("\n\n")) &&
		!(s.phase == chunkTrailers && bytes.Equal(s.header, []byte("\r\n"))) {
		return n, false, nil
	}
	header := s.header
	s.header = nil
	if s.phase == chunkTrailers {
		s.phase = requestHeader
		return n, false, nil
	}
	admit, err := s.request(header)
	return n, admit, err
}

func (s *sessionInput) request(header []byte) (bool, error) {
	req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(header)))
	if err != nil {
		return false, ErrService
	}
	if len(req.TransferEncoding) != 0 {
		s.phase = chunkSize
	} else {
		s.remaining = uint64(req.ContentLength)
	}
	path := req.URL.Path
	if req.Method == http.MethodGet && (path == "/ws" || path == TurnStartPath || path == TurnObservePath) {
		if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || s.phase != requestHeader || s.remaining != 0 {
			return false, ErrService
		}
		s.phase = webSocketFrames
		return true, nil
	}
	return req.Method != http.MethodGet && req.Method != http.MethodHead, nil
}

func (s *sessionInput) chunkLine(line []byte) error {
	if s.phase == chunkEnd {
		if !bytes.Equal(line, []byte("\r\n")) {
			return ErrService
		}
		s.phase = chunkSize
		return nil
	}
	size, _, _ := strings.Cut(string(line), ";")
	n, err := strconv.ParseUint(strings.TrimSpace(size), 16, 64)
	if err != nil {
		return ErrService
	}
	s.remaining = n
	s.phase = chunkEnd
	if n == 0 {
		s.phase = chunkTrailers
	}
	return nil
}

// Count the client mask as part of the bytes to skip. Ping, pong and close
// frames can occur between fragments without completing a data message.
func (s *sessionInput) frameHeader(p []byte) (int, error) {
	n := 0
	if s.used < 2 {
		n = copy(s.frame[s.used:2], p)
		s.used += n
		if s.used < 2 {
			return n, nil
		}
	}
	if s.frame[1]&0x80 == 0 {
		return 0, ErrService
	}
	size := uint64(s.frame[1] & 0x7f)
	end := 2
	switch size {
	case 126:
		end = 4
	case 127:
		end = 10
	}
	more := copy(s.frame[s.used:end], p[n:])
	s.used += more
	if s.used == end {
		switch end {
		case 4:
			size = uint64(binary.BigEndian.Uint16(s.frame[2:]))
		case 10:
			size = binary.BigEndian.Uint64(s.frame[2:])
			if size>>63 != 0 {
				return 0, ErrService
			}
		}
		s.used = 0
		s.remaining = size + 4
		s.finalData = s.frame[0]&0x80 != 0 && s.frame[0]&0x08 == 0
	}
	return n + more, nil
}
