package e2b

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sandbox-gateway/internal/driver"
)

const bootstrapRoot = "/run/grasp-e2b"

func (c *Client) bootstrapFile(ctx context.Context, sb *Sandbox, name string) (string, error) {
	req, err := c.envdRequest(ctx, sb, http.MethodGet, "/files", nil)
	if err != nil {
		return "", err
	}
	q := req.URL.Query()
	q.Set("path", bootstrapRoot+"/"+name)
	q.Set("username", "root")
	req.URL.RawQuery = q.Encode()
	resp, err := c.http.Do(req)
	if err != nil {
		return "", safeTransportError(ctx, "bootstrap file", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", &APIError{Operation: "bootstrap file", HTTPStatus: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxControlResponseBytes+1))
	if err != nil || len(data) > maxControlResponseBytes {
		return "", errors.New("invalid E2B bootstrap file")
	}
	return string(data), nil
}

// StartDetached acknowledges process creation. Wait for its capacity report
// before writing credentials into the private directory.
func (d *Driver) prepareWorkspace(ctx context.Context, r *record, workspace string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := "set -eu; umask 077; install -d -m 700 " + bootstrapRoot + "; mkdir -p -- " + shellQuote(workspace) + " " + shellQuote(driver.SourceDir(workspace)) + "; df -B1 --output=avail -- " + shellQuote(workspace) + " | tail -1 > " + bootstrapRoot + "/capacity.tmp; mv " + bootstrapRoot + "/capacity.tmp " + bootstrapRoot + "/capacity"
	if _, err := d.client.StartDetached(ctx, &r.Provider, command); err != nil {
		return err
	}
	for {
		raw, err := d.client.bootstrapFile(ctx, &r.Provider, "capacity")
		if err == nil {
			available, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if parseErr != nil || available < r.Profile.DiskGi*(1<<30) {
				return errors.New("E2B workspace has insufficient available capacity")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("cannot initialize private E2B workspace")
		case <-time.After(100 * time.Millisecond):
		}
	}
}
