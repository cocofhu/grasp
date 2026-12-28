package stats

// TokenStatsWindow selects the time range preset for token statistics.
//
//grasp:enum
type TokenStatsWindow string

const (
	TokenStatsWindow24h TokenStatsWindow = "24h"
	TokenStatsWindow7d  TokenStatsWindow = "7d"
	TokenStatsWindow30d TokenStatsWindow = "30d"
	TokenStatsWindow90d TokenStatsWindow = "90d"
	TokenStatsWindowAll TokenStatsWindow = "all"
	// TokenStatsWindowCustom is echoed when an explicit from/to range is used.
	TokenStatsWindowCustom TokenStatsWindow = "custom"
	tokenStatsWindowUnset  TokenStatsWindow = ""
)

// TokenStatsBucket sets the width of a time bucket in token statistics.
//
//grasp:enum
type TokenStatsBucket string

const (
	TokenStatsBucketHour  TokenStatsBucket = "hour"
	TokenStatsBucketDay   TokenStatsBucket = "day"
	TokenStatsBucketWeek  TokenStatsBucket = "week"
	tokenStatsBucketUnset TokenStatsBucket = ""
)

// GlobalTokenStatsSource filters aggregate token statistics by source.
//
//grasp:enum
type GlobalTokenStatsSource string

const (
	GlobalTokenStatsSourceAll          GlobalTokenStatsSource = "all"
	GlobalTokenStatsSourceConversation GlobalTokenStatsSource = "conversation"
	globalTokenStatsSourceUnset        GlobalTokenStatsSource = ""
)

// TokenUsageOrder selects the ordering of token usage events.
//
//grasp:enum
type TokenUsageOrder string

const (
	tokenUsageOrderTotal TokenUsageOrder = "total"
	tokenUsageOrderCost  TokenUsageOrder = "cost"
)
