package api

import "strings"

// ActorFromUsername attributes an event to a signed-in member or the system.
func ActorFromUsername(username string) Actor {
	if user := strings.TrimSpace(username); user != "" {
		return Actor{Username: user}
	}
	return SystemActor()
}
func SystemActor() Actor { return Actor{Username: "system", Unattributable: true} }
