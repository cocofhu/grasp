package blob

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func RetryForTest(s *Objects, bucket objectstore.Bucket, ctx context.Context, now time.Time) {
	s.journal = bucket
	s.retryCleanup(ctx, now)
}
