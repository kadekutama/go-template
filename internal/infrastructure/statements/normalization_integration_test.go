package statements

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/service"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// TestNormalizedReferencesMatch proves E10-T04-S20 end to end: a parsed
// external line with non-canonical reference whitespace matches a ledger fact
// whose reference is already canonical, with no change to E04-T01's algorithm.
func TestNormalizedReferencesMatch(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		data           []byte
		expectedGroups []service.MatchGroup
		expectedBreaks []entity.ReconciliationBreak
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "parsed whitespace reference matches canonical ledger reference",
			data: []byte("date,amount,currency,reference\n2026-09-01,10.00,USD,\"  pst-  test  \"\n"),
			expectedGroups: func() []service.MatchGroup {
				data := []byte("date,amount,currency,reference\n2026-09-01,10.00,USD,\"  pst-  test  \"\n")
				lineID := expectedHash(data)[:lineIDHashPrefixLength] + ":0"

				return []service.MatchGroup{
					{
						GroupID:       "grp:run-1:pst- test:0",
						RuleVersion:   "v1",
						Confidence:    "HIGH",
						Decision:      valueobject.MatchMatched,
						LedgerRefs:    []string{"pst-1"},
						ExternalRefs:  []string{lineID},
						LedgerSum:     1000,
						ExternalSum:   1000,
						DecisionActor: "test-actor",
					},
				}
			}(),
			expectedBreaks: []entity.ReconciliationBreak{},
			expectedError:  nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			parser, setupErr := NewParser(testParams(t))
			require.NoError(t, setupErr)

			statement, parseErr := parser.Parse(context.Background(), appport.StatementFormatCSV, tc.data)
			require.NoError(t, parseErr)

			external := ToExternalStatementLines(statement)
			ledger := []service.LedgerFact{
				{
					PostingID:   "pst-1",
					Reference:   "pst- test",
					AmountMinor: 1000,
					AssetCode:   "USD",
					EffectiveAt: utcDate(1),
				},
			}
			config := service.MatchConfig{
				RuleVersion:  "v1",
				TimingWindow: time.Hour,
				Tolerances: []service.TolerancePolicy{
					{Rail: "csv", AssetCode: "USD", ToleranceMinor: 0},
				},
				Actor:    "test-actor",
				Rail:     "csv",
				RunID:    "run-1",
				TenantID: "t-1",
			}

			groups, breaks, err := service.MatchStatements(ledger, external, config)
			assert.Equal(t, tc.expectedGroups, groups)
			assert.Equal(t, tc.expectedBreaks, breaks)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
