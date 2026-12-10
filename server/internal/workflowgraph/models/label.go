package models

import "strings"

// GraphNodeLabel returns a node's display label from a pinned graph snapshot.
// Empty when the node is missing or its label is blank (no nodeID fallback).
func GraphNodeLabel(graph Graph, nodeID string) string {
	if node := graph.FindNode(nodeID); node != nil {
		return strings.TrimSpace(node.Label)
	}
	return ""
}
