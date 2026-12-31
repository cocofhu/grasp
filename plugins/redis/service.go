// Package redis provides peer notifications and temporary turn deltas.
package redis

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	redisclient "github.com/redis/go-redis/v9"
)

type Tenant interface{ TenantID() string }

// Each node has one publisher and one subscription per installation. No
// conversation content, credentials or opaque payloads cross this channel.
type Service struct {
	client  *redisclient.Client
	channel string
	node    string
	sub     *redisclient.PubSub
	wake    chan string
	stop    context.CancelFunc
	workers sync.WaitGroup
	mu      sync.Mutex
	viewers map[string]map[chan struct{}]struct{}
}

func New(ctx context.Context, url string, identity Tenant) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if url == "" {
		return &Service{}, nil
	}
	id := identity.TenantID()
	if id == "" {
		return nil, errors.New("missing installation identity for Redis")
	}
	options, err := redisclient.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid GRASP_REDIS_URL")
	}
	options.MaxRetries = -1
	options.DialTimeout = 300 * time.Millisecond
	options.ReadTimeout = time.Second
	options.WriteTimeout = time.Second
	options.ContextTimeoutEnabled = true
	client := redisclient.NewClient(options)
	// Shutdown is driven by reverse dependency order so draining observers
	// can keep receiving hints while the server stops accepting requests.
	run, stop := context.WithCancel(context.WithoutCancel(ctx))
	s := &Service{client: client, node: rand.Text(), channel: "grasp:" + id + ":conversation", wake: make(chan string, 256), stop: stop, viewers: make(map[string]map[chan struct{}]struct{})}
	s.sub = client.Subscribe(run, s.channel)
	s.workers.Go(func() { s.publish(run) })
	s.workers.Go(func() { s.receive(run) })
	return s, nil
}

func (s *Service) Notify(key string) {
	if key == "" {
		return
	}
	select {
	case s.wake <- key:
	default:
	}
}

// Peer-only hints include the publisher identity. Ordinary wakeups retain
// their wire format and still reach observers on the publishing node.
const peerPrefix = "\x00peer:"

func (s *Service) NotifyPeers(key string) {
	if key != "" && s.node != "" {
		s.Notify(peerPrefix + s.node + ":" + key)
	}
}

func (s *Service) Watch(key string) (<-chan struct{}, func()) {
	if s.client == nil {
		return nil, func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewers[key] == nil {
		s.viewers[key] = make(map[chan struct{}]struct{})
	}
	ch := make(chan struct{}, 1)
	s.viewers[key][ch] = struct{}{}
	return ch, sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.viewers[key], ch)
		if len(s.viewers[key]) == 0 {
			delete(s.viewers, key)
		}
	})
}

func (s *Service) publish(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case key := <-s.wake:
			attempt, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
			err := s.client.Publish(attempt, s.channel, key).Err()
			cancel()
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}
	}
}

func (s *Service) receive(ctx context.Context) {
	messages := s.sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-messages:
			if !ok {
				return
			}
			s.deliver(msg.Payload)
		}
	}
}

func (s *Service) deliver(key string) {
	if stamped, ok := strings.CutPrefix(key, peerPrefix); ok {
		sender, target, valid := strings.Cut(stamped, ":")
		if !valid || sender == "" || sender == s.node {
			return
		}
		key = target
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.viewers[key] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Service) Close(context.Context) error {
	if s.client == nil {
		return nil
	}
	s.stop()
	err := s.sub.Close()
	s.workers.Wait()
	return errors.Join(err, s.client.Close())
}
