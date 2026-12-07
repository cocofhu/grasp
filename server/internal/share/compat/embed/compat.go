package embed

import implementation "github.com/cocofhu/grasp/internal/share/internal/embed"

type (
	Claims = implementation.Claims
	Store  = implementation.Store
)

const (
	SessionTTL = implementation.SessionTTL
	TicketTTL  = implementation.TicketTTL
)

var (
	ErrTicketSpent   = implementation.ErrTicketSpent
	IsSessionToken   = implementation.IsSessionToken
	NewStore         = implementation.NewStore
	ValidTicketShape = implementation.ValidTicketShape
)
