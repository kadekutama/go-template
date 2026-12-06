package statements

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// testRegistry is the shared asset registry for parser tests. It is a real
// domain registry, not a hand-written test double.
func testRegistry(t *testing.T) *valueobject.Registry {
	t.Helper()

	registry, err := valueobject.NewRegistry(
		valueobject.AssetInfo{Code: "USD", Exponent: 2, Kind: valueobject.AssetKindFiat},
		valueobject.AssetInfo{Code: "JPY", Exponent: 0, Kind: valueobject.AssetKindFiat},
	)
	require.NoError(t, err)

	return &registry
}

// testParams supplies valid, deterministic constructor params.
func testParams(t *testing.T) Params {
	t.Helper()

	return Params{
		Registry:      testRegistry(t),
		ParserVersion: "test-v1",
		MaxInputBytes: 1 << 20,
	}
}

// expectedHash computes SHA-256 independently of the production helper.
func expectedHash(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// utcDate builds a stable 2026-09 UTC date for golden expectations.
func utcDate(day int) time.Time {
	return time.Date(2026, time.September, day, 0, 0, 0, 0, time.UTC)
}
