package models

import (
	"crypto/sha256"
	"fmt"
)

// WorkflowDeliveryID is the stable message id shared by retries, receipts
// and transcript readers. These request keys are persisted across upgrades.
func WorkflowDeliveryID(runID, requestID string) string {
	key := sha256.Sum256([]byte(runID + "\x00" + requestID))
	return fmt.Sprintf("workflow-%x", key)
}

func WorkflowInitialRequest(visitID uint, kind RunSessionTurnKind) string {
	return fmt.Sprintf("visit-%d-%s", visitID, kind)
}

func WorkflowReplyRequest(visitID uint, key string) string {
	return fmt.Sprintf("visit-%d-user-%s", visitID, key)
}

func WorkflowConfirmKey(index int) string {
	return fmt.Sprintf("confirm-%d", index)
}

func WorkflowFollowupRequest(visitID uint, index int) string {
	return fmt.Sprintf("visit-%d-followup-%d", visitID, index)
}
