package sqlutil_test

import (
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/storage/sqlutil"
)

func TestEscapeLikePatternMatchesLiteralSubstrings(t *testing.T) {
	db, err := databasetest.Connect(t, databasetest.PostgresDSN(t)).DB()
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ term, other string }{
		{"50%", "500"},
		{"a_b", "aXb"},
		{`a\b`, "ab"},
		{`\%_\`, `\suffix\`},
	} {
		pattern := "%" + sqlutil.EscapeLikePattern(tc.term) + "%"
		var match, falsePositive bool
		err := db.QueryRowContext(t.Context(),
			`SELECT $1 LIKE $2 ESCAPE '\', $3 LIKE $4 ESCAPE '\'`,
			"pre"+tc.term+"post", pattern, tc.other, pattern).Scan(&match, &falsePositive)
		if err != nil || !match || falsePositive {
			t.Errorf("term %q, pattern %q: match=%v, matched %q=%v, err=%v",
				tc.term, pattern, match, tc.other, falsePositive, err)
		}
	}
}
