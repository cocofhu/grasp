package link

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// TurnLossHeader is meaningful only on the authenticated Turn observation
// stream. A proxy error, including a bare 410, says nothing about a Worker.
const TurnLossHeader = "X-Grasp-Turn-Loss"

// TurnLossProof binds a stable supervisor lookup to the signed request URI
// (including Chat, operation, lease, cursor and purpose) and original Worker.
// The Runner boot ID survives link reconnects, but never a process restart.
func TurnLossProof(secret []byte, uri, original, boot, current string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = fmt.Fprintf(mac, "grasp-turn-loss-v1\n%s\n%s\n%s\n%s", uri, original, boot, current)
	return boot + ":" + current + ":" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyTurnLoss distinguishes a restarted supervisor from an empty or
// replaced slot on the original one. Never accept a claim about a live match.
func VerifyTurnLoss(secret []byte, uri, original, proof string) (string, bool) {
	boot, rest, _ := strings.Cut(proof, ":")
	current, _, ok := strings.Cut(rest, ":")
	originalBoot, worker, _ := strings.Cut(original, ".")
	if !ok || len(secret) == 0 || boot == "" || originalBoot == "" || worker == "" || current == original ||
		!hmac.Equal([]byte(proof), []byte(TurnLossProof(secret, uri, original, boot, current))) {
		return "", false
	}
	if current != "" && (!strings.HasPrefix(current, boot+".") || current == boot+".") {
		return "", false
	}
	switch {
	case boot != originalBoot:
		return "runner restarted", true
	case current == "":
		return "worker exited", true
	default:
		return "worker replaced", true
	}
}
