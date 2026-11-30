package statements

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// TestParseGolden proves all three formats decode their golden fixtures into
// the exact expected statement, including minor units, signs, ordering, raw
// lineage, and snapshot identity.
func TestParseGolden(t *testing.T) {
	t.Parallel()

	camtData, err := os.ReadFile("testdata/camt053_valid.xml")
	require.NoError(t, err)

	bai2Data, err := os.ReadFile("testdata/bai2_valid.txt")
	require.NoError(t, err)

	csvData, err := os.ReadFile("testdata/csv_valid.csv")
	require.NoError(t, err)

	type testCase struct {
		name           string
		format         appport.StatementFormat
		data           []byte
		expectedResult appport.BankStatement
		expectedError  error
	}

	testCases := []testCase{
		{
			name:   "camt053 multi statement with two formats and a reference fallback",
			format: appport.StatementFormatCAMT053,
			data:   camtData,
			expectedResult: func() appport.BankStatement {
				return appport.BankStatement{
					Format:        appport.StatementFormatCAMT053,
					AccountIBAN:   "DE89370400440532013000",
					SourceAccount: "DE89370400440532013000",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst-test-transfer-01",
							AmountMinor: -25000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "DEBT",
							Raw:         `<Ntry><Amt Ccy="USD">250.00</Amt><CdtDbtInd>DEBT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><Refs><AcctSvcrRef>  pst-test-transfer-01  </AcctSvcrRef></Refs></TxDtls></NtryDtls></Ntry>`,
						},
						{
							Reference:   "pst-credit-01",
							AmountMinor: 10000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "CREDIT",
							Raw:         `<Ntry><Amt Ccy="USD">100.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><Refs><AcctSvcrRef>pst-credit-01</AcctSvcrRef></Refs></TxDtls></NtryDtls></Ntry>`,
						},
						{
							Reference:   "fallback ref jpy",
							AmountMinor: 1000,
							AssetCode:   valueobject.AssetCode("JPY"),
							BookedAt:    utcDate(2),
							Description: "fallback ref jpy",
							Type:        "CREDIT",
							Raw:         `<Ntry><Amt Ccy="JPY">1000</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-02</Dt></BookgDt><AddtlTxInf>fallback ref jpy</AddtlTxInf></Ntry>`,
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(3),
					Hash:          expectedHash(camtData),
					ParserVersion: "test-v1",
					RawLineage:    string(camtData),
				}
			}(),
			expectedError: nil,
		},
		{
			name:   "bai2 continuation folded into one detail line",
			format: appport.StatementFormatBAI2,
			data:   bai2Data,
			expectedResult: func() appport.BankStatement {
				return appport.BankStatement{
					Format:        appport.StatementFormatBAI2,
					AccountIBAN:   "ACCT-01",
					SourceAccount: "ACCT-01",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst-bai2-credit-01",
							AmountMinor: 25000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "continued text",
							Type:        "195",
							Raw:         "16,ACCT-01,195,250.00,,,pst-bai2-credit-01,/88,continued text/",
						},
						{
							Reference:   "pst-bai2-debit-01",
							AmountMinor: -7500,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "495",
							Raw:         "16,ACCT-01,495,75.00,,,pst-bai2-debit-01,/",
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(bai2Data),
					ParserVersion: "test-v1",
					RawLineage:    string(bai2Data),
				}
			}(),
			expectedError: nil,
		},
		{
			name:   "csv BOM and quoted fields",
			format: appport.StatementFormatCSV,
			data:   csvData,
			expectedResult: func() appport.BankStatement {
				return appport.BankStatement{
					Format:        appport.StatementFormatCSV,
					AccountIBAN:   "csv",
					SourceAccount: "csv",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst, csv-01",
							AmountMinor: 25000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: `quoted "text"`,
							Type:        "CREDIT",
							Raw:         `2026-09-01,250.00,USD,"pst, csv-01",CREDIT,"quoted ""text"""`,
						},
						{
							Reference:   "pst-csv-02",
							AmountMinor: -7500,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "second",
							Type:        "DEBIT",
							Raw:         "2026-09-01,-75.00,USD,pst-csv-02,DEBIT,second",
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(csvData),
					ParserVersion: "test-v1",
					RawLineage:    string(csvData),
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

			statement, err := parser.Parse(context.Background(), tc.format, tc.data)
			assert.Equal(t, tc.expectedResult, statement)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
