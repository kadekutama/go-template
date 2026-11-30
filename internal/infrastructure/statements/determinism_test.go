package statements

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// TestParseDeterministic proves identical bytes produce byte-identical
// statements on repeated calls, including hash, line order, and raw lineage.
func TestParseDeterministic(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		format         appport.StatementFormat
		data           []byte
		expectedResult appport.BankStatement
		expectedError  error
	}

	testCases := []testCase{
		{
			name:   "csv parsed twice",
			format: appport.StatementFormatCSV,
			data:   []byte("date,amount,currency,reference\n2026-09-01,10.00,USD,pst-1\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("date,amount,currency,reference\n2026-09-01,10.00,USD,pst-1\n")

				return appport.BankStatement{
					Format:        appport.StatementFormatCSV,
					AccountIBAN:   "csv",
					SourceAccount: "csv",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst-1",
							AmountMinor: 1000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "",
							Raw:         "2026-09-01,10.00,USD,pst-1",
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			parser, setupErr := NewParser(testParams(t))
			require.NoError(t, setupErr)

			first, firstErr := parser.Parse(context.Background(), tc.format, tc.data)
			assert.Equal(t, tc.expectedResult, first)
			assert.Equal(t, tc.expectedError, firstErr)

			second, secondErr := parser.Parse(context.Background(), tc.format, tc.data)
			assert.Equal(t, tc.expectedResult, second)
			assert.Equal(t, tc.expectedError, secondErr)
		})
	}
}
