package gmail

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eliottraguin/area/server/internal/engine"
)

func TestMissingSendTable(t *testing.T) {
	cause := &pgconn.PgError{Code: "42P01", Message: "private data"}
	err := reservationError(fmt.Errorf("reserve: %w", cause))
	var failure *engine.NodeError
	if !errors.As(err, &failure) || !failure.Permanent || failure.Code != "gmail_schema_missing" || strings.Contains(err.Error(), cause.Message) {
		t.Fatalf("unexpected failure: %v", err)
	}
}
