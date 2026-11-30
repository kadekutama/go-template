// Package statements adapts bank statement files to the application
// StatementParser port (E10-T04). It parses camt.053 XML, BAI2, and CSV into
// checked int64 minor units with immutable source identity, and collects every
// malformed record instead of dropping it. Parsing is pure: no I/O beyond the
// input bytes and no wall-clock reads.
package statements

import (
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/shared/kernel/validate"
)

// Adapter-local typed error codes. Stable UPPER_SNAKE tokens are mapped by
// application/interface layers onto the AppError envelope.
const (
	// CodeInvalidConfig reports missing or contradictory constructor params.
	CodeInvalidConfig = "STATEMENT_INVALID_CONFIG"
	// CodeUnsupportedFormat reports an unknown or empty format token.
	CodeUnsupportedFormat = "STATEMENT_UNSUPPORTED_FORMAT"
	// CodeEmptyInput reports nil, empty, or whitespace-only data.
	CodeEmptyInput = "STATEMENT_EMPTY_INPUT"
	// CodeInputTooLarge reports input over the size invariant.
	CodeInputTooLarge = "STATEMENT_INPUT_TOO_LARGE"
	// CodeInvalidAmount reports non-numeric text or excess fractional digits.
	CodeInvalidAmount = "STATEMENT_INVALID_AMOUNT"
	// CodeAmountOverflow reports int64 minor-unit overflow.
	CodeAmountOverflow = "STATEMENT_AMOUNT_OVERFLOW"
	// CodeInvalidHeader reports a CSV file missing required headers.
	CodeInvalidHeader = "STATEMENT_INVALID_HEADER"
	// CodeReferenceRequired reports a record with no usable reference.
	CodeReferenceRequired = "STATEMENT_REFERENCE_REQUIRED"
	// CodeOrphanContinuation reports a BAI2 continuation without a detail.
	CodeOrphanContinuation = "STATEMENT_ORPHAN_CONTINUATION"
	// CodeParseErrors is the aggregate code for collected record failures.
	CodeParseErrors = "STATEMENT_PARSE_ERRORS"
	// CodeInvalidXML reports a malformed camt.053 document.
	CodeInvalidXML = "STATEMENT_INVALID_XML"
	// CodeInvalidAsset reports an asset code absent from the registry.
	CodeInvalidAsset = "STATEMENT_INVALID_ASSET"
	// CodeInvalidDate reports an unusable booked or coverage date.
	CodeInvalidDate = "STATEMENT_INVALID_DATE"
	// CodeInvalidTypeCode reports an unsupported BAI2 type code.
	CodeInvalidTypeCode = "STATEMENT_INVALID_TYPE_CODE"
)

// Safe messages never include source bytes, account numbers, or references.
const (
	msgInvalidConfig      = "statements: parser params are invalid"
	msgUnsupportedFormat  = "statements: unsupported statement format"
	msgEmptyInput         = "statements: statement data is empty"
	msgInputTooLarge      = "statements: statement data exceeds the size limit"
	msgInvalidAmount      = "statements: amount has invalid digits or precision"
	msgAmountOverflow     = "statements: amount overflows int64 minor units"
	msgInvalidHeader      = "statements: required CSV headers are missing"
	msgReferenceRequired  = "statements: record has no usable reference"
	msgOrphanContinuation = "statements: continuation record has no detail record"
	msgParseErrors        = "statements: some records could not be parsed"
	msgInvalidDate        = "statements: record has an unusable date"
	msgInvalidAsset       = "statements: record has an unsupported asset code"
	msgInvalidTypeCode    = "statements: record has an unsupported BAI2 type code"
)

// Params wires a Parser (Parameter Object pattern). The registry is a pointer
// so a missing seam is a typed constructor error rather than (nil, nil).
type Params struct {
	Registry      *valueobject.Registry `validate:"-"`
	ParserVersion string                `validate:"required,min=1,max=64"`
	MaxInputBytes int64                 `validate:"required,min=1"`
}

// Validate checks construction params deterministically.
func (p Params) Validate() error {
	if err := validate.Struct("statements", "params", p); err != nil {
		return configError(msgInvalidConfig + ": " + err.Error())
	}

	if p.Registry == nil {
		return configError(msgInvalidConfig + ": asset registry is required")
	}

	return nil
}
