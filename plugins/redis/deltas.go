package redis

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"

	redisclient "github.com/redis/go-redis/v9"
)

// Deltas keeps one expiring hash per installation, session and turn. The
// execution journal selects committed positions. A staged field alone never
// authorizes publication, completion or a new prompt.
type Deltas interface {
	Enabled() bool
	PutDelta(context.Context, string, string, int, []byte) error
	ReadDeltas(context.Context, string, string, int, int) ([][]byte, error)
}

func (s *Service) Enabled() bool { return s.client != nil }

func (s *Service) deltaKey(session, turn string) string {
	encode := base64.RawURLEncoding.EncodeToString
	return s.channel + ":delta:" + encode([]byte(session)) + ":" + encode([]byte(turn))
}

// The caller holds the execution lock. A rollback can leave an uncommitted
// slot, which the next attempt replaces. Never extend a missing prefix.
var putDelta = redisclient.NewScript(`
if ARGV[1] ~= '1' and redis.call('HEXISTS', KEYS[1], ARGV[2]) == 0 then
  return redis.error_reply('missing turn prefix')
end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[3])
redis.call('EXPIRE', KEYS[1], 86400)
return 1`)

func (s *Service) PutDelta(ctx context.Context, session, turn string, position int, body []byte) error {
	if position < 1 || session == "" || turn == "" || len(body) == 0 {
		return errors.New("invalid delta")
	}
	return putDelta.Run(ctx, s.client, []string{s.deltaKey(session, turn)}, position, position-1, body).Err()
}

// ReadDeltas reads the inclusive range. Missing fields stop replay before a
// caller can move its cursor past the hole.
func (s *Service) ReadDeltas(ctx context.Context, session, turn string, first, last int) ([][]byte, error) {
	if first < 1 || last < first || session == "" || turn == "" {
		return nil, errors.New("invalid delta range")
	}
	fields := make([]string, last-first+1)
	for i := range fields {
		fields[i] = strconv.Itoa(first + i)
	}
	values, err := s.client.HMGet(ctx, s.deltaKey(session, turn), fields...).Result()
	if err != nil {
		return nil, err
	}
	out := make([][]byte, len(values))
	for i, v := range values {
		raw, ok := v.(string)
		if !ok {
			return out[:i], redisclient.Nil
		}
		out[i] = []byte(raw)
	}
	return out, nil
}
