package resident

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/manager/monitor"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
)

func (s *Service) StartMetrics(ctx context.Context, tenant, endpoint string) {
	s.metrics = monitor.New(s.db, tenant, endpoint, s.mgr.OpenMetrics)
	go s.metrics.Run(ctx)
}

func (s *Service) Metrics(ctx context.Context, id string, from, to int64) (sandboxapi.MetricsWindow, error) {
	return s.metrics.Read(ctx, id, from, to)
}
