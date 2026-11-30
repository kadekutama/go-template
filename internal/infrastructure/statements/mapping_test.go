package statements

import (
	"testing"

	"github.com/stretchr/testify/assert"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

func TestToExternalStatementLines(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		statement      appport.BankStatement
		expectedResult []entity.ExternalStatementLine
	}

	testCases := []testCase{
		{
			name: "maps snapshot identity onto external lines",
			statement: appport.BankStatement{
				Format:        appport.StatementFormatCSV,
				AccountIBAN:   "ACCT-01",
				SourceAccount: "ACCT-01",
				Lines: []appport.StatementLine{
					{
						Reference:   "pst-1",
						AmountMinor: 2500,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Raw:         "raw-1",
					},
					{
						Reference:   "pst-2",
						AmountMinor: -750,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(2),
						Raw:         "raw-2",
					},
				},
				CoverageStart: utcDate(1),
				CoverageEnd:   utcDate(3),
				Hash:          "abcdef1234567890",
				ParserVersion: "test-v1",
				RawLineage:    "whole-file",
			},
			expectedResult: []entity.ExternalStatementLine{
				{
					LineID:        "abcdef123456:0",
					SourceAccount: "ACCT-01",
					Reference:     "pst-1",
					AmountMinor:   2500,
					AssetCode:     "USD",
					EffectiveAt:   utcDate(1),
					Hash:          "abcdef1234567890",
					ParserVersion: "test-v1",
					RawLineage:    "raw-1",
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(3),
				},
				{
					LineID:        "abcdef123456:1",
					SourceAccount: "ACCT-01",
					Reference:     "pst-2",
					AmountMinor:   -750,
					AssetCode:     "USD",
					EffectiveAt:   utcDate(2),
					Hash:          "abcdef1234567890",
					ParserVersion: "test-v1",
					RawLineage:    "raw-2",
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(3),
				},
			},
		},
		{
			name: "empty statement yields empty slice",
			statement: appport.BankStatement{
				Format: appport.StatementFormatCSV,
				Hash:   "abcdef1234567890",
			},
			expectedResult: []entity.ExternalStatementLine{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := ToExternalStatementLines(tc.statement)
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}
