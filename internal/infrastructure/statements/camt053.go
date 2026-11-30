package statements

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// The camt.053.001.02 subset read by this adapter. Unknown elements are
// ignored; only the fields needed for reconciliation are decoded.
type camtDocument struct {
	XMLName    xml.Name        `xml:"Document"`
	Statements []camtStatement `xml:"BkToCstmrStmt>Stmt"`
}

type camtStatement struct {
	XMLName xml.Name    `xml:"Stmt"`
	ID      string      `xml:"Id"`
	Account camtAccount `xml:"Acct"`
	Period  camtPeriod  `xml:"FrToDt"`
	Entries []camtEntry `xml:"Ntry"`
}

type camtAccount struct {
	IBAN  string `xml:"Id>IBAN"`
	Other string `xml:"Id>Othr>Id"`
}

type camtPeriod struct {
	From string `xml:"FrDtTm"`
	To   string `xml:"ToDtTm"`
}

type camtEntry struct {
	XMLName        xml.Name     `xml:"Ntry"`
	Amount         camtAmount   `xml:"Amt"`
	CdtDbtInd      string       `xml:"CdtDbtInd"`
	BookedDate     string       `xml:"BookgDt>Dt"`
	BookedDateTime string       `xml:"BookgDt>DtTm"`
	Details        []camtTxDtls `xml:"NtryDtls>TxDtls"`
	Additional     string       `xml:"AddtlTxInf"`
}

type camtAmount struct {
	Ccy   string `xml:"Ccy,attr"`
	Value string `xml:",chardata"`
}

type camtTxDtls struct {
	Refs       camtRefs `xml:"Refs"`
	Additional string   `xml:"AddtlTxInf"`
}

type camtRefs struct {
	AcctSvcrRef string `xml:"AcctSvcrRef"`
	TxID        string `xml:"TxId"`
}

// parseCamt053 decodes one camt.053 document. It returns the valid lines and a
// list of coded record failures; no source text is copied into a failure.
func parseCamt053(data []byte, params Params) (appport.BankStatement, []recordError) {
	if params.Registry == nil {
		return appport.BankStatement{}, []recordError{{code: CodeInvalidConfig, index: 1}}
	}

	var doc camtDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return appport.BankStatement{}, []recordError{{code: CodeInvalidXML, index: 1}}
	}

	failures := []recordError{}
	lines := make([]appport.StatementLine, 0)
	fragments := camtEntryRawFragments(data)

	var (
		coverageStart time.Time
		coverageEnd   time.Time
		entryIndex    int
	)

	for _, stmt := range doc.Statements {
		statementID := strings.TrimSpace(stmt.ID)
		account := accountOf(stmt.Account)

		if statementID == "" {
			failures = append(failures, recordError{code: CodeInvalidXML, index: len(lines) + len(failures) + 1})
		}

		if account == "" {
			failures = append(failures, recordError{code: CodeInvalidXML, index: len(lines) + len(failures) + 1})
		}

		start, end, periodErr := parseCamtPeriod(stmt.Period)
		if periodErr != nil {
			failures = append(failures, recordError{code: CodeInvalidDate, index: len(lines) + len(failures) + 1})
		}

		for _, entry := range stmt.Entries {
			index := entryIndex
			entryIndex++

			raw := ""
			if index < len(fragments) {
				raw = fragments[index]
			}

			line, booked, err := parseCamtEntry(entry, raw, params)
			if err != nil {
				failures = append(failures, recordError{code: errorCode(err), index: len(lines) + len(failures) + 1})

				continue
			}

			lines = append(lines, line)

			if periodErr == nil && !start.IsZero() {
				coverageStart, coverageEnd = mergeCoverage(coverageStart, coverageEnd, start, end)
			} else {
				coverageStart, coverageEnd = extendCoverage(coverageStart, coverageEnd, booked)
			}
		}

		if len(stmt.Entries) == 0 && periodErr == nil && !start.IsZero() {
			coverageStart, coverageEnd = mergeCoverage(coverageStart, coverageEnd, start, end)
		}
	}

	return appport.BankStatement{
		Format:        appport.StatementFormatCAMT053,
		AccountIBAN:   firstAccount(doc),
		SourceAccount: firstAccount(doc),
		Lines:         lines,
		CoverageStart: coverageStart,
		CoverageEnd:   coverageEnd,
	}, failures
}

func accountOf(account camtAccount) string {
	if iban := strings.TrimSpace(account.IBAN); iban != "" {
		return iban
	}

	return strings.TrimSpace(account.Other)
}

func firstAccount(doc camtDocument) string {
	for _, stmt := range doc.Statements {
		if account := accountOf(stmt.Account); account != "" {
			return account
		}
	}

	return ""
}

// parseCamtPeriod returns a nil error when no period is present. A present but
// malformed or inverted period is a coded STATEMENT_INVALID_DATE failure.
func parseCamtPeriod(period camtPeriod) (time.Time, time.Time, error) {
	from := strings.TrimSpace(period.From)

	to := strings.TrimSpace(period.To)
	if from == "" && to == "" {
		return time.Time{}, time.Time{}, nil
	}

	start, startErr := parseStatementDate(from)

	end, endErr := parseStatementDate(to)
	if startErr != nil || endErr != nil || !start.Before(end) {
		return time.Time{}, time.Time{}, entity.NewError(CodeInvalidDate, msgInvalidDate)
	}

	return start, end, nil
}

func parseCamtEntry(entry camtEntry, raw string, params Params) (appport.StatementLine, time.Time, error) {
	if err := rejectSignedAmount(entry.Amount.Value); err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	info, err := params.Registry.Lookup(valueobject.AssetCode(entry.Amount.Ccy))
	if err != nil {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidAsset, msgInvalidAsset)
	}

	amount, err := parseMinorUnits(entry.Amount.Value, info.Exponent)
	if err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	switch entry.CdtDbtInd {
	case "DEBT":
		amount = -amount
	case "CREDIT":
	default:
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidTypeCode, msgInvalidTypeCode)
	}

	dateText := entry.BookedDate
	if dateText == "" {
		dateText = entry.BookedDateTime
	}

	booked, err := parseStatementDate(dateText)
	if err != nil {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidDate, msgInvalidDate)
	}

	ref, description := resolveCamtReference(entry)
	if ref == "" {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeReferenceRequired, msgReferenceRequired)
	}

	return appport.StatementLine{
		Reference:   normalizeReferenceForLine(ref),
		AmountMinor: amount,
		AssetCode:   info.Code,
		BookedAt:    booked,
		Description: description,
		Type:        entry.CdtDbtInd,
		Raw:         raw,
	}, booked, nil
}

// resolveCamtReference applies the documented fallback order:
// AcctSvcrRef, then TxDtls/AddtlTxInf, then Ntry/AddtlTxInf. Every candidate
// is trimmed so a whitespace-only value is treated as absent.
func resolveCamtReference(entry camtEntry) (string, string) {
	ref := ""

	for _, detail := range entry.Details {
		if candidate := strings.TrimSpace(detail.Refs.AcctSvcrRef); candidate != "" {
			ref = candidate

			break
		}
	}

	if ref == "" {
		for _, detail := range entry.Details {
			if candidate := strings.TrimSpace(detail.Additional); candidate != "" {
				ref = candidate

				break
			}
		}
	}

	description := strings.TrimSpace(entry.Additional)
	if ref == "" {
		ref = description
	}

	if description == "" {
		for _, detail := range entry.Details {
			if candidate := strings.TrimSpace(detail.Additional); candidate != "" {
				description = candidate

				break
			}
		}
	}

	return ref, description
}

// camtEntryRawFragments returns the exact source text of each Ntry element in
// document order. Token offsets come from the decoder, so the fragment is the
// immutable source excerpt rather than a re-serialized approximation.
func camtEntryRawFragments(data []byte) []string {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	fragments := make([]string, 0)

	var (
		depth int
		start int
	)

	for {
		position := decoder.InputOffset()

		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			return fragments
		}

		if err != nil {
			return fragments
		}

		switch element := token.(type) {
		case xml.StartElement:
			if element.Name.Local == "Ntry" && depth == 0 {
				start = int(position)
				depth = 1

				continue
			}

			if depth > 0 {
				depth++
			}
		case xml.EndElement:
			if depth == 0 {
				continue
			}

			depth--
			if depth == 0 && element.Name.Local == "Ntry" && start <= int(decoder.InputOffset()) {
				fragments = append(fragments, strings.TrimSpace(string(data[start:decoder.InputOffset()])))
			}
		}
	}
}

// parseStatementDate accepts the date forms used by camt.053, BAI2, and CSV.
func parseStatementDate(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, entity.NewError(CodeInvalidDate, msgInvalidDate)
	}

	for _, layout := range []string{time.RFC3339Nano, "2006-01-02", "20060102", "060102"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}

	return time.Time{}, entity.NewError(CodeInvalidDate, msgInvalidDate)
}

// extendCoverage keeps the earliest and latest booked date, ensuring a strict
// interval even when every line shares one day.
func extendCoverage(start, end, booked time.Time) (time.Time, time.Time) {
	if booked.IsZero() {
		return start, end
	}

	dayStart := time.Date(booked.Year(), booked.Month(), booked.Day(), 0, 0, 0, 0, time.UTC)

	dayEnd := dayStart.AddDate(0, 0, 1)
	if start.IsZero() || dayStart.Before(start) {
		start = dayStart
	}

	if end.IsZero() || dayEnd.After(end) {
		end = dayEnd
	}

	return start, end
}

// mergeCoverage unions two explicit intervals across statements/groups.
func mergeCoverage(start, end, nextStart, nextEnd time.Time) (time.Time, time.Time) {
	if nextStart.IsZero() || nextEnd.IsZero() {
		return start, end
	}

	if start.IsZero() || nextStart.Before(start) {
		start = nextStart
	}

	if end.IsZero() || nextEnd.After(end) {
		end = nextEnd
	}

	return start, end
}
