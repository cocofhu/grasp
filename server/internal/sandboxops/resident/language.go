package resident

import "github.com/cocofhu/grasp/internal/lang"

// Language reports the platform language for shared project diagnostics.
// Conversation text and previews resolve their own session's language.
func (*Service) Language(uint) lang.Tag { return lang.Default }
