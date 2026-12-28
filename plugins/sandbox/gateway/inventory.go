package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

const inventoryPath = "/api/v1/sandboxes"

// Inventory distinguishes a missing guest from an unobserved pool. A start
// reservation does not have a pool-qualified ID until a Gateway acknowledges it.
type Inventory struct {
	Guests      []GWSandbox
	observed    map[string]bool
	unavailable map[string]error
}

func (i Inventory) Err() error {
	var failures []error
	for pool, err := range i.unavailable {
		failures = append(failures, fmt.Errorf("gateway %q inventory: %w", pool, err))
	}
	return errors.Join(failures...)
}

// Observed authorizes negative observations only within complete pool lists.
func (i Inventory) Observed(id string) bool {
	pool, _, err := splitGatewayID(id)
	if err != nil {
		return len(i.unavailable) == 0
	}
	return i.observed[pool]
}

func (i Inventory) Statuses() map[string]string {
	statuses := make(map[string]string, len(i.Guests))
	for _, sb := range i.Guests {
		statuses[sb.ID] = normalizeGWStatus(string(sb.Status))
	}
	return statuses
}

// ManagedInventory retains healthy pools when a sibling is unavailable.
func (m *Manager) ManagedInventory(ctx context.Context) Inventory {
	if m.gw == nil {
		return Inventory{}
	}
	inventory := m.gw.inventory(ctx, inventoryPath)
	inventory.Guests = slices.DeleteFunc(inventory.Guests, func(row GWSandbox) bool { return row.Labels[managedByLabel] != m.installationID })
	return inventory
}

// Keep requests independent and results in pool order. A partial result must
// never be passed off as a complete list to callers that cannot use Observed.
func (g *GatewayClient) inventory(ctx context.Context, path string) Inventory {
	clients := g.connections()
	type observation struct {
		rows []GWSandbox
		err  error
	}
	results := make([]observation, len(clients))
	var group sync.WaitGroup
	for index, client := range clients {
		group.Go(func() {
			bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			results[index].rows, results[index].err = client.poolInventory(bounded, path)
		})
	}
	group.Wait()
	inventory := Inventory{observed: make(map[string]bool, len(results))}
	for j, out := range results {
		if out.err != nil {
			if inventory.unavailable == nil {
				inventory.unavailable = make(map[string]error)
			}
			inventory.unavailable[clients[j].id] = out.err
			continue
		}
		inventory.observed[clients[j].id] = true
		inventory.Guests = append(inventory.Guests, out.rows...)
	}
	return inventory
}

func (g *GatewayClient) poolInventory(ctx context.Context, path string) ([]GWSandbox, error) {
	rows, err := g.readInventory(ctx, path)
	if errors.Is(err, errObservationChanged) {
		return g.readInventory(ctx, path)
	}
	return rows, err
}

func (sb *GWSandbox) listenerBinding() string {
	if sb.Status == sandboxstate.SandboxGatewayStopped {
		return ""
	}
	return sb.RuntimeBinding
}

func (g *GatewayClient) readInventory(ctx context.Context, path string) ([]GWSandbox, error) {
	var out struct {
		Sandboxes []GWSandbox `json:"sandboxes"`
	}
	order := g.bridge.begin()
	if err := g.requestControl(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.Sandboxes == nil {
		return nil, errors.New("missing Gateway inventory")
	}
	current := make(map[string]string, len(out.Sandboxes))
	for j := range out.Sandboxes {
		sb := &out.Sandboxes[j]
		native := sb.ID
		if _, ok := current[native]; ok || sb.Labels[gatewayBindingLabel] != g.id {
			return nil, errors.New("invalid Gateway inventory binding")
		}
		if err := g.describe(sb); err != nil {
			return nil, err
		}
		current[native] = sb.listenerBinding()
	}
	if g.bridge != nil && path == inventoryPath && !g.bridge.observeList(order, current) {
		return nil, errObservationChanged
	}
	return out.Sandboxes, nil
}

// CloseReservation requires every potential owner to reject delayed creates.
// Missing support, a lost reply or an already admitted guest keeps the slot
// reserved until another inventory pass can settle it.
func (m *Manager) CloseReservation(ctx context.Context, name string) bool {
	clients := m.gw.connections()
	body := map[string]string{"installation": m.installationID, "name": name}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	confirmed := make([]bool, len(clients))
	var group sync.WaitGroup
	for i, client := range clients {
		group.Go(func() {
			var result struct {
				Closed bool `json:"closed"`
			}
			err := client.requestControl(ctx, http.MethodPost, "/api/v1/reservations/close", body, &result)
			confirmed[i] = err == nil && result.Closed
		})
	}
	group.Wait()
	return len(clients) > 0 && !slices.Contains(confirmed, false)
}
