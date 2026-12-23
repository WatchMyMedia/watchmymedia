package db

import (
	"database/sql/driver"
	"errors"
	"strings"

	"modernc.org/sqlite"
)

// Fold is how searches compare names and titles: without regard to case, in
// any alphabet. SQLite's own lower() and LIKE only know the English one's
// capitals, so queries fold with the function of the same name, which must
// not be used in an index, a view or a trigger: other programs that open the
// database don't have it.
func Fold(s string) string { return strings.ToLower(s) }

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		s, ok := args[0].(string)
		if !ok {
			return nil, errors.New("fold takes text")
		}
		return Fold(s), nil
	})
}
