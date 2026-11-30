package statements

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

type csvRow struct {
	fields  []string
	raw     string
	lineNum int
}

// parseCSV decodes CSV with a stripped UTF-8 BOM and RFC 4180 quoting. One bad
// row contributes a coded failure while the remaining rows are retained.
func parseCSV(data []byte, params Params) (appport.BankStatement, []recordError) {
	if params.Registry == nil {
		return appport.BankStatement{}, []recordError{{code: CodeInvalidConfig, index: 1}}
	}

	clean := strings.TrimPrefix(string(data), "\ufeff")
	reader := csv.NewReader(strings.NewReader(clean))
	reader.FieldsPerRecord = -1

	rows := make([]csvRow, 0)
	failures := []recordError{}
	recordIndex := 0

	for {
		recordIndex++

		before := reader.InputOffset()
		fields, err := reader.Read()
		after := reader.InputOffset()

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			code := CodeParseErrors
			if recordIndex == 1 {
				code = CodeInvalidHeader
			}

			failures = append(failures, recordError{code: code, index: recordIndex})

			continue
		}

		raw := strings.TrimSuffix(clean[before:after], "\n")
		raw = strings.TrimSuffix(raw, "\r")
		rows = append(rows, csvRow{fields: fields, raw: raw, lineNum: recordIndex})
	}

	if len(rows) == 0 {
		return appport.BankStatement{Format: appport.StatementFormatCSV}, failures
	}

	columns := make(map[string]int, len(rows[0].fields))
	for i, name := range rows[0].fields {
		columns[strings.ToLower(strings.TrimSpace(name))] = i
	}

	for _, required := range []string{"date", "amount", "currency", "reference"} {
		if _, ok := columns[required]; !ok {
			return appport.BankStatement{Format: appport.StatementFormatCSV}, append(failures,
				recordError{code: CodeInvalidHeader, index: rows[0].lineNum})
		}
	}

	account := csvAccount(rows[1:], columns)

	lines := make([]appport.StatementLine, 0)

	var coverageStart, coverageEnd time.Time

	for _, current := range rows[1:] {
		line, booked, err := parseCSVRow(current.fields, columns, params)
		if err != nil {
			failures = append(failures, recordError{code: errorCode(err), index: current.lineNum})

			continue
		}

		line.Raw = current.raw
		lines = append(lines, line)
		coverageStart, coverageEnd = extendCoverage(coverageStart, coverageEnd, booked)
	}

	return appport.BankStatement{
		Format:        appport.StatementFormatCSV,
		AccountIBAN:   account,
		SourceAccount: account,
		Lines:         lines,
		CoverageStart: coverageStart,
		CoverageEnd:   coverageEnd,
	}, failures
}

// csvAccount takes the first non-empty account value from the data rows, never
// from the header cell. A missing account column falls back to the format label.
func csvAccount(rows []csvRow, columns map[string]int) string {
	index, ok := columns["account"]
	if !ok {
		return "csv"
	}

	for _, row := range rows {
		if index < len(row.fields) {
			if value := strings.TrimSpace(row.fields[index]); value != "" {
				return value
			}
		}
	}

	return "csv"
}

func parseCSVRow(fields []string, columns map[string]int, params Params) (appport.StatementLine, time.Time, error) {
	value := func(name string) string {
		index, ok := columns[name]
		if !ok || index >= len(fields) {
			return ""
		}

		return strings.TrimSpace(fields[index])
	}

	booked, err := parseStatementDate(value("date"))
	if err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	info, err := params.Registry.Lookup(valueobject.AssetCode(value("currency")))
	if err != nil {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidAsset, msgInvalidAsset)
	}

	amount, err := parseMinorUnits(value("amount"), info.Exponent)
	if err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	reference := value("reference")
	if reference == "" {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeReferenceRequired, msgReferenceRequired)
	}

	return appport.StatementLine{
		Reference:   normalizeReferenceForLine(reference),
		AmountMinor: amount,
		AssetCode:   info.Code,
		BookedAt:    booked,
		Description: value("description"),
		Type:        value("type"),
	}, booked, nil
}
