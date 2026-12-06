package runtime

// kimiCodeRegion names region aliases recognized by the Kimi Code environment.
//
//grasp:enum
type kimiCodeRegion string

const (
	kimiRegionUnset         kimiCodeRegion = ""
	kimiRegionCN            kimiCodeRegion = "cn"
	kimiRegionChina         kimiCodeRegion = "china"
	kimiRegionDomestic      kimiCodeRegion = "domestic"
	kimiRegionInternal      kimiCodeRegion = "internal"
	kimiRegionIntl          kimiCodeRegion = "intl"
	kimiRegionInternational kimiCodeRegion = "international"
	kimiRegionPublic        kimiCodeRegion = "public"
	kimiRegionGlobal        kimiCodeRegion = "global"
	kimiRegionAI            kimiCodeRegion = "ai"
)

// codeBuddyRegion names region aliases recognized by the CodeBuddy environment.
//
//grasp:enum
type codeBuddyRegion string

const (
	codeBuddyRegionUnset         codeBuddyRegion = ""
	codeBuddyRegionPublic        codeBuddyRegion = "public"
	codeBuddyRegionIntl          codeBuddyRegion = "intl"
	codeBuddyRegionInternational codeBuddyRegion = "international"
	codeBuddyRegionInternal      codeBuddyRegion = "internal"
	codeBuddyRegionCN            codeBuddyRegion = "cn"
	codeBuddyRegionChina         codeBuddyRegion = "china"
	codeBuddyRegionIOA           codeBuddyRegion = "ioa"
	codeBuddyRegionStaging       codeBuddyRegion = "staging"
)

// traeRegion names region aliases recognized by the Trae environment.
//
//grasp:enum
type traeRegion string

const (
	traeRegionUnset         traeRegion = ""
	traeRegionIntl          traeRegion = "intl"
	traeRegionInternational traeRegion = "international"
	traeRegionPublic        traeRegion = "public"
	traeRegionAI            traeRegion = "ai"
	traeRegionCN            traeRegion = "cn"
	traeRegionChina         traeRegion = "china"
	traeRegionInternal      traeRegion = "internal"
)

// codexAuthMode identifies known auth_mode values in a Codex login file.
//
//grasp:enum
type codexAuthMode string

const (
	codexAuthModeAPIKeyLegacy      codexAuthMode = "apikey"
	codexAuthModeAPIKeySnake       codexAuthMode = "api_key"
	codexAuthModeAPIKeyHyphen      codexAuthMode = "api-key"
	codexAuthModeChatGPT           codexAuthMode = "chatgpt"
	codexAuthModeChatGPTAuthTokens codexAuthMode = "chatgpt_auth_tokens"
)
