package sqlutil

import (
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestEscapeLikePatternMatchesLiteralSubstrings(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, tc := range []struct{ term, other string }{
		{"50%", "500"},
		{"a_b", "aXb"},
		{`a\b`, "ab"},
		{`\%_\`, `\suffix\`},
	} {
		pattern := "%" + EscapeLikePattern(tc.term) + "%"
		var match, falsePositive bool
		err := db.QueryRowContext(t.Context(),
			`SELECT ? LIKE ? ESCAPE '\', ? LIKE ? ESCAPE '\'`,
			"pre"+tc.term+"post", pattern, tc.other, pattern).Scan(&match, &falsePositive)
		if err != nil || !match || falsePositive {
			t.Errorf("term %q, pattern %q: match=%v, matched %q=%v, err=%v",
				tc.term, pattern, match, tc.other, falsePositive, err)
		}
	}
}
