package api

// AuditOutcome is the recorded result in AuditEvent.Outcome.
//
//grasp:enum
type AuditOutcome string

const (
	AuditOutcomeOK   AuditOutcome = "ok"
	AuditOutcomeFail AuditOutcome = "fail"
)

// CallerKind is the attribution class in AuditEvent.CallerKind.
//
//grasp:enum
type CallerKind string

const (
	CallerKindUnset    CallerKind = ""
	CallerKindMember   CallerKind = "member"
	CallerKindAPIKey   CallerKind = "apikey"
	CallerKindSystem   CallerKind = "system"
	CallerKindExternal CallerKind = "external"
)
