// Package authhttp binds the HTTP code during its relocation.
package authhttp

import transport "github.com/cocofhu/grasp/internal/identity/internal/authcore"

type HTTP = transport.HTTP
type MeResponse = transport.MeResponse

const CookieName = transport.CookieName

var (
	NewHTTP            = transport.NewHTTP
	ClearSessionCookie = transport.ClearSessionCookie
	GetSession         = transport.GetSession
	SetSessionCookie   = transport.SetSessionCookie
	ValidateRedirect   = transport.ValidateRedirect
)
