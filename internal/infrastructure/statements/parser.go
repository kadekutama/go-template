package statements

import (
	"context"
	"errors"
	"strings"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/service"
)

// Parser implements appport.StatementParser for the three supported bank
// statement formats. It is immutable after construction and safe for
// concurrent use; all state lives in validated Params and the input bytes.
type Parser struct {
	params Params
}

// NewParser validates its Parameter Object and returns a typed config error
// instead of a nil parser with no error.
func NewParser(params Params) (*Parser, error) {
	if err := params.Validate(); err != nil {
		return nil, err
	}

	return &Parser{params: params}, nil
}

// Parse decodes one statement file. Valid lines are returned even when the
// error is non-nil: the error is a *StatementParseError aggregate listing every
// rejected record, so no external fact is silently dropped.
func (p *Parser) Parse(ctx context.Context, format appport.StatementFormat, data []byte) (appport.BankStatement, error) {
	if err := ctx.Err(); err != nil {
		return appport.BankStatement{}, err
	}

	if len(data) == 0 || strings.TrimSpace(string(data)) == "" {
		return appport.BankStatement{}, entity.NewError(CodeEmptyInput, msgEmptyInput)
	}

	if int64(len(data)) > p.params.MaxInputBytes {
		return appport.BankStatement{}, entity.NewError(CodeInputTooLarge, msgInputTooLarge)
	}

	var (
		statement appport.BankStatement
		failures  []recordError
	)

	switch format {
	case appport.StatementFormatCAMT053:
		statement, failures = parseCamt053(data, p.params)
	case appport.StatementFormatBAI2:
		statement, failures = parseBAI2(data, p.params)
	case appport.StatementFormatCSV:
		statement, failures = parseCSV(data, p.params)
	default:
		return appport.BankStatement{}, entity.NewError(CodeUnsupportedFormat, msgUnsupportedFormat)
	}

	statement.Hash = hashRaw(data)
	statement.ParserVersion = p.params.ParserVersion
	statement.RawLineage = string(data)

	if len(failures) > 0 {
		return statement, newStatementParseError(failures)
	}

	return statement, nil
}

// normalizeReferenceForLine applies the E04-T01 canonical key at the parser
// boundary so ledger and external references use the same rule.
func normalizeReferenceForLine(ref string) string {
	return service.NormalizeReference(ref)
}

// errorCode extracts a stable adapter code from a typed error.
func errorCode(err error) string {
	if coded, ok := errors.AsType[*entity.Error](err); ok {
		return coded.Code
	}

	return CodeParseErrors
}
