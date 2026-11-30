package statements

import (
	"strconv"
	"strings"

	"github.com/kadekutama/go-template/internal/domain/entity"
)

// recordError is one rejected source record. It carries only a stable code and
// a one-based position; raw source text is never copied into an error.
type recordError struct {
	code  string
	index int
}

// StatementParseError is the aggregate returned when at least one record is
// rejected. Valid lines are still returned by Parse alongside this error, so
// callers can persist the good snapshot and surface every rejection.
type StatementParseError struct {
	base    *entity.Error
	records []recordError
}

// newStatementParseError builds an aggregate from coded record failures.
func newStatementParseError(records []recordError) *StatementParseError {
	return &StatementParseError{
		base:    entity.NewError(CodeParseErrors, msgParseErrors),
		records: append([]recordError(nil), records...),
	}
}

// Error implements error. Only codes and positions are rendered.
func (e *StatementParseError) Error() string {
	if e == nil || e.base == nil {
		return CodeParseErrors + ": " + msgParseErrors
	}

	if len(e.records) == 0 {
		return e.base.Error()
	}

	parts := make([]string, 0, len(e.records))

	for _, rec := range e.records {
		parts = append(parts, rec.code+"@"+strconv.Itoa(rec.index))
	}

	return e.base.Error() + " (" + strings.Join(parts, ", ") + ")"
}

// Unwrap keeps typed entity error inspection working through errors.As.
func (e *StatementParseError) Unwrap() error {
	if e == nil || e.base == nil {
		return nil
	}

	return e.base
}

// Codes returns the stable failure codes in record order.
func (e *StatementParseError) Codes() []string {
	if e == nil {
		return nil
	}

	codes := make([]string, 0, len(e.records))

	for _, rec := range e.records {
		codes = append(codes, rec.code)
	}

	return codes
}

// Errors returns one typed entity error per rejected record.
func (e *StatementParseError) Errors() []error {
	if e == nil {
		return nil
	}

	errs := make([]error, 0, len(e.records))

	for _, rec := range e.records {
		errs = append(errs, entity.NewError(rec.code, "record "+strconv.Itoa(rec.index)+" rejected"))
	}

	return errs
}

// Len reports the number of rejected records.
func (e *StatementParseError) Len() int {
	if e == nil {
		return 0
	}

	return len(e.records)
}

// configError wraps a missing or contradictory constructor parameter.
func configError(message string) error {
	return entity.NewError(CodeInvalidConfig, message)
}
