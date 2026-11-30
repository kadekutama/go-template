package statements

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// TestParseCollectsMalformedRecords proves valid lines survive alongside a
// coded aggregate describing every rejected source record. Record positions
// are true one-based source positions even when a read fails.
func TestParseCollectsMalformedRecords(t *testing.T) {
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
			name:   "camt one bad amount and one good entry",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">0.001</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>bad</AddtlTxInf></Ntry><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>good</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">0.001</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>bad</AddtlTxInf></Ntry><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>good</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return appport.BankStatement{
					Format:        appport.StatementFormatCAMT053,
					AccountIBAN:   "ACCT-01",
					SourceAccount: "ACCT-01",
					Lines: []appport.StatementLine{
						{
							Reference:   "good",
							AmountMinor: 1000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "good",
							Type:        "CREDIT",
							Raw:         `<Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>good</AddtlTxInf></Ntry>`,
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 1}}),
		},
		{
			name:   "camt overflow amount is collected",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">92233720368547758.08</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>overflow</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">92233720368547758.08</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>overflow</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return appport.BankStatement{
					Format:        appport.StatementFormatCAMT053,
					AccountIBAN:   "ACCT-01",
					SourceAccount: "ACCT-01",
					Lines:         []appport.StatementLine{},
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeAmountOverflow, index: 1}}),
		},
		{
			name:   "camt signed amount is rejected before sign normalization",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">-250.00</Amt><CdtDbtInd>DEBT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>signed</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>ACCT-01</IBAN></Id></Acct><Ntry><Amt Ccy="USD">-250.00</Amt><CdtDbtInd>DEBT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>signed</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return appport.BankStatement{
					Format:        appport.StatementFormatCAMT053,
					AccountIBAN:   "ACCT-01",
					SourceAccount: "ACCT-01",
					Lines:         []appport.StatementLine{},
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 1}}),
		},
		{
			name:   "bai2 orphan continuation",
			format: appport.StatementFormatBAI2,
			data:   []byte("01,R,O,1,260901,0000,USD,2/\n88,orphan/\n16,ACCT-01,195,10.00,,,pst-1,/\n49,10.00,2,1/\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("01,R,O,1,260901,0000,USD,2/\n88,orphan/\n16,ACCT-01,195,10.00,,,pst-1,/\n49,10.00,2,1/\n")

				return appport.BankStatement{
					Format:        appport.StatementFormatBAI2,
					AccountIBAN:   "ACCT-01",
					SourceAccount: "ACCT-01",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst-1",
							AmountMinor: 1000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "195",
							Raw:         "16,ACCT-01,195,10.00,,,pst-1,/",
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeOrphanContinuation, index: 1}}),
		},
		{
			name:   "csv bad amount row keeps true source index",
			format: appport.StatementFormatCSV,
			data:   []byte("date,amount,currency,reference\n2026-09-01,abc,USD,pst-bad\n2026-09-01,10.00,USD,pst-good\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("date,amount,currency,reference\n2026-09-01,abc,USD,pst-bad\n2026-09-01,10.00,USD,pst-good\n")

				return appport.BankStatement{
					Format:        appport.StatementFormatCSV,
					AccountIBAN:   "csv",
					SourceAccount: "csv",
					Lines: []appport.StatementLine{
						{
							Reference:   "pst-good",
							AmountMinor: 1000,
							AssetCode:   valueobject.AssetCode("USD"),
							BookedAt:    utcDate(1),
							Description: "",
							Type:        "",
							Raw:         "2026-09-01,10.00,USD,pst-good",
						},
					},
					CoverageStart: utcDate(1),
					CoverageEnd:   utcDate(2),
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 2}}),
		},
		{
			name:   "csv syntax error and later amount error keep source indices",
			format: appport.StatementFormatCSV,
			data:   []byte("date,amount,currency,reference\n2026-09-01,10\"00,USD,pst-syntax\n2026-09-01,abc,USD,pst-amount\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("date,amount,currency,reference\n2026-09-01,10\"00,USD,pst-syntax\n2026-09-01,abc,USD,pst-amount\n")

				return appport.BankStatement{
					Format:        appport.StatementFormatCSV,
					AccountIBAN:   "csv",
					SourceAccount: "csv",
					Lines:         []appport.StatementLine{},
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{
				{code: CodeParseErrors, index: 2},
				{code: CodeInvalidAmount, index: 3},
			}),
		},
		{
			name:   "csv missing required header",
			format: appport.StatementFormatCSV,
			data:   []byte("date,amount,reference\n2026-09-01,10.00,pst-1\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("date,amount,reference\n2026-09-01,10.00,pst-1\n")

				return appport.BankStatement{
					Format:        appport.StatementFormatCSV,
					AccountIBAN:   "",
					SourceAccount: "",
					Lines:         nil,
					Hash:          expectedHash(data),
					ParserVersion: "test-v1",
					RawLineage:    string(data),
				}
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeInvalidHeader, index: 1}}),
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
