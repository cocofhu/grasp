package notification

import (
	"testing"
	"time"

	runapi "github.com/cocofhu/grasp/internal/run/api"
)

func TestMapRunToNotification(t *testing.T) {
	start := time.Date(2026, 8, 10, 12, 0, 0, 0, time.UTC)
	ok, mapped := mapRunToNotification(runapi.NotificationRun{
		ID: "r1", Status: "completed", Title: "Run r1", WorkflowName: "demo-wf",
		StartedAt: start, DurationSec: 1,
	})
	if !mapped || ok.RunID != "r1" || ok.Status != "completed" {
		t.Fatalf("completed map=%+v mapped=%v", ok, mapped)
	}
	if _, mapped := mapRunToNotification(runapi.NotificationRun{ID: "r3", Status: "running"}); mapped {
		t.Fatal("running must not map")
	}
	blank, mapped := mapRunToNotification(runapi.NotificationRun{
		ID: "r1", Status: "completed", Title: "  ", WorkflowName: "demo-wf", StartedAt: start,
	})
	if !mapped || blank.Title != "demo-wf" {
		t.Fatalf("title fallback=%+v", blank)
	}
	idTitle, mapped := mapRunToNotification(runapi.NotificationRun{
		ID: "r2", Status: "completed", StartedAt: start,
	})
	if !mapped || idTitle.Title != "r2" {
		t.Fatalf("id fallback=%+v", idTitle)
	}

	if !isNoisyNotificationTitle("运行中 3 / 暂停 1") {
		t.Fatal("expected noisy")
	}
	if isNoisyNotificationTitle("产物这里根据Run 分页") {
		t.Fatal("did not expect noisy")
	}
	noisy, mapped := mapRunToNotification(runapi.NotificationRun{
		ID: "r1", Status: "completed", Title: "运行中 2 · 等待人工 1",
		WorkflowName: "自我迭代", StartedAt: start, DurationSec: 120,
	})
	if !mapped || !noisy.TitleNeutral || noisy.Title != "自我迭代 · completed" {
		t.Fatalf("neutral=%+v", noisy)
	}
	wantFinish := start.Add(120 * time.Second)
	gotFinish, err := time.Parse(time.RFC3339Nano, noisy.FinishedApprox)
	if err != nil || !gotFinish.Equal(wantFinish) {
		t.Fatalf("finishedApprox=%q want %v err=%v", noisy.FinishedApprox, wantFinish, err)
	}
}
