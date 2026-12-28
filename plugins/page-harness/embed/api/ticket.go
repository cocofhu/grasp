package api

import "errors"

// ErrEmbedTicketSpent covers unknown, expired and already redeemed tickets.
var ErrEmbedTicketSpent = errors.New("embed ticket spent")
