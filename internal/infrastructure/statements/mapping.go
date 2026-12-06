package statements

import (
	"strconv"
	"strings"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
)

// lineIDHashPrefixLength is the hash prefix used in deterministic line IDs.
const lineIDHashPrefixLength = 12

// ToExternalStatementLines maps a parsed statement onto E04-T01's immutable
// snapshot shape. Every identity field is copied from the statement so a match
// decision never depends on a mutable or inferred value.
func ToExternalStatementLines(statement appport.BankStatement) []entity.ExternalStatementLine {
	prefix := "line"
	if len(statement.Hash) >= lineIDHashPrefixLength {
		prefix = statement.Hash[:lineIDHashPrefixLength]
	}

	lines := make([]entity.ExternalStatementLine, 0, len(statement.Lines))
	for i, line := range statement.Lines {
		lines = append(lines, entity.ExternalStatementLine{
			LineID:        prefix + ":" + strconv.Itoa(i),
			SourceAccount: strings.TrimSpace(statement.SourceAccount),
			Reference:     line.Reference,
			AmountMinor:   line.AmountMinor,
			AssetCode:     string(line.AssetCode),
			EffectiveAt:   line.BookedAt,
			Hash:          statement.Hash,
			ParserVersion: statement.ParserVersion,
			RawLineage:    line.Raw,
			CoverageStart: statement.CoverageStart,
			CoverageEnd:   statement.CoverageEnd,
		})
	}

	return lines
}
