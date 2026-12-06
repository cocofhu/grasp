package lang

// primaryLanguage identifies supported primary subtags in Accept-Language.
//
//grasp:enum
type primaryLanguage string

const (
	primaryChinese primaryLanguage = "zh"
	primaryEnglish primaryLanguage = "en"
)
