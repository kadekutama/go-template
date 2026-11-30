package statements

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"github.com/kadekutama/go-template/internal/domain/entity"
)

const (
	decimalBase = 10
	decimalBits = 64
)

// parseMinorUnits converts a display decimal string into checked int64 minor
// units using the registry exponent. It never uses a floating-point type and
// never rounds: a value with more fractional digits than the asset exponent is
// rejected instead of silently truncated.
//
// strconv.ParseInt validates the digits, applies the sign, and reports overflow
// as strconv.ErrRange, so no hand-written digit scan or magnitude loop is
// needed. The only parser-specific rules are the exponent padding and the
// no-silent-truncation check.
func parseMinorUnits(raw string, exponent int) (int64, error) {
	invalidAmount := entity.NewError(CodeInvalidAmount, msgInvalidAmount)

	value := strings.TrimSpace(raw)

	whole, frac, hasDot := strings.Cut(value, ".")
	if whole == "" || whole == "+" || whole == "-" || (hasDot && len(frac) > exponent) {
		return 0, invalidAmount
	}

	digits := whole
	if exponent > 0 {
		digits += frac + strings.Repeat("0", exponent-len(frac))
	}

	amount, err := strconv.ParseInt(digits, decimalBase, decimalBits)
	if errors.Is(err, strconv.ErrRange) {
		return 0, entity.NewError(CodeAmountOverflow, msgAmountOverflow)
	}

	if err != nil {
		return 0, invalidAmount
	}

	return amount, nil
}

// rejectSignedAmount rejects explicit signs for formats whose sign is carried
// by a separate indicator (camt.053 CdtDbtInd, BAI2 type code). CSV keeps its
// explicit signed amount and therefore does not use this guard; rejecting the
// sign prevents a second negation from inverting the direction of money.
func rejectSignedAmount(raw string) error {
	value := strings.TrimSpace(raw)
	if strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-") {
		return entity.NewError(CodeInvalidAmount, msgInvalidAmount)
	}

	return nil
}

// hashRaw returns the hex SHA-256 of the exact input bytes. The hash is the
// immutable source identity recorded on every parsed statement snapshot.
func hashRaw(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}
