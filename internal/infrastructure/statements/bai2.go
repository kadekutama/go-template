package statements

import (
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

const (
	bai2GroupRecord        = "01"
	bai2DetailRecord       = "16"
	bai2ContinuationRecord = "88"
	bai2GroupTrailer       = "49"
	bai2FileTrailer        = "99"

	bai2DateIndex        = 4
	bai2CurrencyIndex    = 6
	bai2BankRefIndex     = 5
	bai2CustomerRefIndex = 6
	bai2MinDetailFields  = 4
)

// bai2State holds the mutable parse state for one file. Keeping it in one
// place bounds each record handler's complexity and keeps line order stable.
type bai2State struct {
	currency      string
	account       string
	groupDate     time.Time
	lastLineIndex int
	coverageStart time.Time
	coverageEnd   time.Time
	lines         []appport.StatementLine
	failures      []recordError
}

func newBAI2State() *bai2State {
	return &bai2State{
		lastLineIndex: -1,
		lines:         make([]appport.StatementLine, 0),
		failures:      []recordError{},
	}
}

func (s *bai2State) addFailure(code string) {
	s.failures = append(s.failures, recordError{
		code:  code,
		index: len(s.lines) + len(s.failures) + 1,
	})
}

func (s *bai2State) applyGroup(fields []string) {
	if len(fields) > bai2CurrencyIndex {
		s.currency = strings.TrimSpace(fields[bai2CurrencyIndex])
	}

	if len(fields) > bai2DateIndex {
		if parsed, err := parseStatementDate(fields[bai2DateIndex]); err == nil {
			s.groupDate = parsed
		} else {
			s.addFailure(CodeInvalidDate)
		}

		return
	}

	s.addFailure(CodeInvalidDate)
}

// closeGroup ends the current BAI2 group. A continuation after a group trailer
// has no detail to fold into and must fail as an orphan.
func (s *bai2State) closeGroup() {
	s.lastLineIndex = -1
	s.currency = ""
	s.groupDate = time.Time{}
}

func (s *bai2State) appendDetail(fields []string, params Params) {
	if s.account == "" && len(fields) > 1 {
		s.account = strings.TrimSpace(fields[1])
	}

	line, booked, err := parseBAI2Detail(fields, s.currency, s.groupDate, params)
	if err != nil {
		s.addFailure(errorCode(err))
		s.lastLineIndex = -1

		return
	}

	line.Raw = strings.Join(fields, ",") + "/"
	s.lines = append(s.lines, line)
	s.lastLineIndex = len(s.lines) - 1
	s.coverageStart, s.coverageEnd = extendCoverage(s.coverageStart, s.coverageEnd, booked)
}

func (s *bai2State) appendContinuation(fields []string) {
	if s.lastLineIndex < 0 || len(fields) < 2 {
		s.addFailure(CodeOrphanContinuation)

		return
	}

	continued := strings.TrimSpace(fields[1])
	s.lines[s.lastLineIndex].Raw += strings.Join(fields, ",") + "/"

	if s.lines[s.lastLineIndex].Description == "" {
		s.lines[s.lastLineIndex].Description = continued

		return
	}

	s.lines[s.lastLineIndex].Description += " " + continued
}

func (s *bai2State) statement() appport.BankStatement {
	return appport.BankStatement{
		Format:        appport.StatementFormatBAI2,
		AccountIBAN:   s.account,
		SourceAccount: s.account,
		Lines:         s.lines,
		CoverageStart: s.coverageStart,
		CoverageEnd:   s.coverageEnd,
	}
}

// parseBAI2 decodes BAI2 group/account/detail/continuation records. A `88`
// record is folded into the preceding `16` detail and never becomes a line of
// its own; an orphan continuation is a coded failure.
func parseBAI2(data []byte, params Params) (appport.BankStatement, []recordError) {
	if params.Registry == nil {
		return appport.BankStatement{}, []recordError{{code: CodeInvalidConfig, index: 1}}
	}

	state := newBAI2State()

	for rawRecord := range strings.SplitSeq(string(data), "/") {
		record := strings.TrimSpace(rawRecord)
		if record == "" {
			continue
		}

		fields := strings.Split(record, ",")

		switch fields[0] {
		case bai2GroupRecord:
			state.applyGroup(fields)
		case bai2DetailRecord:
			state.appendDetail(fields, params)
		case bai2ContinuationRecord:
			state.appendContinuation(fields)
		case bai2GroupTrailer:
			state.closeGroup()
		case bai2FileTrailer:
		default:
			state.addFailure(CodeInvalidTypeCode)
		}
	}

	return state.statement(), state.failures
}

func parseBAI2Detail(fields []string, currency string, groupDate time.Time, params Params) (appport.StatementLine, time.Time, error) {
	if len(fields) < bai2MinDetailFields {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidAmount, msgInvalidAmount)
	}

	if groupDate.IsZero() {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidDate, msgInvalidDate)
	}

	if err := rejectSignedAmount(fields[3]); err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	info, err := params.Registry.Lookup(valueobject.AssetCode(currency))
	if err != nil {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidAsset, msgInvalidAsset)
	}

	amount, err := parseMinorUnits(fields[3], info.Exponent)
	if err != nil {
		return appport.StatementLine{}, time.Time{}, err
	}

	typeCode := strings.TrimSpace(fields[2])

	switch {
	case strings.HasPrefix(typeCode, "1"):
	case strings.HasPrefix(typeCode, "4"):
		amount = -amount
	default:
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeInvalidTypeCode, msgInvalidTypeCode)
	}

	ref := ""
	if len(fields) > bai2BankRefIndex {
		ref = strings.TrimSpace(fields[bai2BankRefIndex])
	}

	if ref == "" && len(fields) > bai2CustomerRefIndex {
		ref = strings.TrimSpace(fields[bai2CustomerRefIndex])
	}

	if ref == "" {
		return appport.StatementLine{}, time.Time{}, entity.NewError(CodeReferenceRequired, msgReferenceRequired)
	}

	return appport.StatementLine{
		Reference:   normalizeReferenceForLine(ref),
		AmountMinor: amount,
		AssetCode:   info.Code,
		BookedAt:    groupDate,
		Description: "",
		Type:        typeCode,
	}, groupDate, nil
}
