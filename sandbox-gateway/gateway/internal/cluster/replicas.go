package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A route is a snapshot for one dispatch. Only local configuration can
// supply an origin. An empty origin denotes this exact Gateway process.
type RunnerRoute struct {
	Owner, Connection, Origin string
}

var (
	replicaName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,63}$")
	nonce       = regexp.MustCompile("^[A-Z2-7]{26,64}$")
	errReplicas = errors.New("expected SBGW_REPLICA_ID and unique name=https://host[:port] entries in SBGW_REPLICA_ORIGINS")
)

func validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host ||
		strings.ContainsAny(u.Host, "*%") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() == "" {
		return true
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port != 0
}

// ConfigureReplicas runs once at startup, before publishing any lease.
// The random component fences old processes even when a name is reused.
func (r *Routes) ConfigureReplicas(self, origins string) error {
	if self == "" && origins == "" {
		return nil
	}
	peers := make(map[string]string)
	seen := make(map[string]bool)
	for entry := range strings.SplitSeq(origins, ",") {
		name, origin, _ := strings.Cut(entry, "=")
		if !replicaName.MatchString(name) || !validOrigin(origin) || peers[name] != "" || seen[origin] {
			return errReplicas
		}
		peers[name] = origin
		seen[origin] = true
	}
	if peers[self] == "" {
		return errReplicas
	}
	delete(peers, self)
	r.peers = peers
	r.owner = self + "." + r.owner
	return nil
}

func (l *RunnerLease) Connection() string { return l.record.Connection }

// Lookup never turns untrusted Redis data into a host or a URL.
func (r *Routes) Lookup(ctx context.Context, pool, instance, binding string) (RunnerRoute, bool) {
	if r == nil || binding == "" {
		return RunnerRoute{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := r.cache.Get(ctx, r.key(pool, instance)).Result()
	var rec runnerRecord
	if err != nil || json.Unmarshal([]byte(raw), &rec) != nil || rec.Pool != pool || rec.Instance != instance || rec.Binding != binding || !nonce.MatchString(rec.Connection) {
		return RunnerRoute{}, false
	}
	route := RunnerRoute{Owner: rec.Owner, Connection: rec.Connection}
	if rec.Owner == r.owner {
		return route, true
	}
	name, process, _ := strings.Cut(rec.Owner, ".")
	route.Origin = r.peers[name]
	if route.Origin == "" || !nonce.MatchString(process) {
		return RunnerRoute{}, false
	}
	return route, true
}
