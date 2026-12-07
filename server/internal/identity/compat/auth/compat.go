// Package auth binds existing authentication callers during the relocation.
package auth

import implementation "github.com/cocofhu/grasp/internal/identity/internal/authcore"

type (
	Service    = implementation.Service
	MeResponse = implementation.MeResponse
)

const CookieName = implementation.CookieName

var (
	ClearSessionCookie = implementation.ClearSessionCookie
	GetSession         = implementation.GetSession
	NewService         = implementation.NewService
	SetSessionCookie   = implementation.SetSessionCookie
	ValidateRedirect   = implementation.ValidateRedirect
)
