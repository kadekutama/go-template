package statements

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

// TestParseReviewFindings covers the end-to-end behavior demanded by review
// findings CR-001, CR-002, CR-004, and CR-005.
func TestParseReviewFindings(t *testing.T) {
	t.Parallel()

	makeExpected := func(
		data []byte,
		format appport.StatementFormat,
		account string,
		lines []appport.StatementLine,
		start, end time.Time,
	) appport.BankStatement {
		return appport.BankStatement{
			Format:        format,
			AccountIBAN:   account,
			SourceAccount: account,
			Lines:         lines,
			CoverageStart: start,
			CoverageEnd:   end,
			Hash:          expectedHash(data),
			ParserVersion: "test-v1",
			RawLineage:    string(data),
		}
	}

	type testCase struct {
		name           string
		format         appport.StatementFormat
		data           []byte
		expectedResult appport.BankStatement
		expectedError  error
	}

	testCases := []testCase{
		{
			name:   "camt TxDtls AddtlTxInf supplies the reference",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><AddtlTxInf>pst-tx-fallback</AddtlTxInf></TxDtls></NtryDtls></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><AddtlTxInf>pst-tx-fallback</AddtlTxInf></TxDtls></NtryDtls></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return makeExpected(data, appport.StatementFormatCAMT053, "A1", []appport.StatementLine{
					{
						Reference:   "pst-tx-fallback",
						AmountMinor: 1000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Description: "pst-tx-fallback",
						Type:        "CREDIT",
						Raw:         `<Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><AddtlTxInf>pst-tx-fallback</AddtlTxInf></TxDtls></NtryDtls></Ntry>`,
					},
				}, utcDate(1), utcDate(2))
			}(),
			expectedError: nil,
		},
		{
			name:   "camt whitespace-only reference fails",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><Refs><AcctSvcrRef>   </AcctSvcrRef></Refs></TxDtls></NtryDtls></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><NtryDtls><TxDtls><Refs><AcctSvcrRef>   </AcctSvcrRef></Refs></TxDtls></NtryDtls></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return makeExpected(data, appport.StatementFormatCAMT053, "A1", []appport.StatementLine{}, time.Time{}, time.Time{})
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeReferenceRequired, index: 1}}),
		},
		{
			name:   "camt missing Id and Acct are collected",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return makeExpected(data, appport.StatementFormatCAMT053, "", []appport.StatementLine{
					{
						Reference:   "pst-1",
						AmountMinor: 1000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Description: "pst-1",
						Type:        "CREDIT",
						Raw:         `<Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry>`,
					},
				}, utcDate(1), utcDate(2))
			}(),
			expectedError: newStatementParseError([]recordError{
				{code: CodeInvalidXML, index: 1},
				{code: CodeInvalidXML, index: 2},
			}),
		},
		{
			name:   "camt multi statement coverage is unioned",
			format: appport.StatementFormatCAMT053,
			data:   []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><FrToDt><FrDtTm>2026-09-01T00:00:00Z</FrDtTm><ToDtTm>2026-09-02T00:00:00Z</ToDtTm></FrToDt><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry></Stmt><Stmt><Id>S2</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><FrToDt><FrDtTm>2026-09-02T00:00:00Z</FrDtTm><ToDtTm>2026-09-03T00:00:00Z</ToDtTm></FrToDt><Ntry><Amt Ccy="USD">20.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-02</Dt></BookgDt><AddtlTxInf>pst-2</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`),
			expectedResult: func() appport.BankStatement {
				data := []byte(`<Document><BkToCstmrStmt><Stmt><Id>S1</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><FrToDt><FrDtTm>2026-09-01T00:00:00Z</FrDtTm><ToDtTm>2026-09-02T00:00:00Z</ToDtTm></FrToDt><Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry></Stmt><Stmt><Id>S2</Id><Acct><Id><IBAN>A1</IBAN></Id></Acct><FrToDt><FrDtTm>2026-09-02T00:00:00Z</FrDtTm><ToDtTm>2026-09-03T00:00:00Z</ToDtTm></FrToDt><Ntry><Amt Ccy="USD">20.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-02</Dt></BookgDt><AddtlTxInf>pst-2</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`)

				return makeExpected(data, appport.StatementFormatCAMT053, "A1", []appport.StatementLine{
					{
						Reference:   "pst-1",
						AmountMinor: 1000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Description: "pst-1",
						Type:        "CREDIT",
						Raw:         `<Ntry><Amt Ccy="USD">10.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-1</AddtlTxInf></Ntry>`,
					},
					{
						Reference:   "pst-2",
						AmountMinor: 2000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(2),
						Description: "pst-2",
						Type:        "CREDIT",
						Raw:         `<Ntry><Amt Ccy="USD">20.00</Amt><CdtDbtInd>CREDIT</CdtDbtInd><BookgDt><Dt>2026-09-02</Dt></BookgDt><AddtlTxInf>pst-2</AddtlTxInf></Ntry>`,
					},
				}, utcDate(1), utcDate(3))
			}(),
			expectedError: nil,
		},
		{
			name:   "bai2 continuation after group trailer is orphaned",
			format: appport.StatementFormatBAI2,
			data:   []byte("01,R,O,1,260901,0000,USD,2/\n16,A1,195,10.00,,,pst-1,/\n49,10.00,1,1/\n88,orphan/\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("01,R,O,1,260901,0000,USD,2/\n16,A1,195,10.00,,,pst-1,/\n49,10.00,1,1/\n88,orphan/\n")

				return makeExpected(data, appport.StatementFormatBAI2, "A1", []appport.StatementLine{
					{
						Reference:   "pst-1",
						AmountMinor: 1000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Description: "",
						Type:        "195",
						Raw:         "16,A1,195,10.00,,,pst-1,/",
					},
				}, utcDate(1), utcDate(2))
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeOrphanContinuation, index: 2}}),
		},
		{
			name:   "bai2 invalid group date is collected",
			format: appport.StatementFormatBAI2,
			data:   []byte("01,R,O,1,not-a-date,0000,USD,2/\n16,A1,195,10.00,,,pst-1,/\n49,10.00,1,1/\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("01,R,O,1,not-a-date,0000,USD,2/\n16,A1,195,10.00,,,pst-1,/\n49,10.00,1,1/\n")

				return makeExpected(data, appport.StatementFormatBAI2, "A1", []appport.StatementLine{}, time.Time{}, time.Time{})
			}(),
			expectedError: newStatementParseError([]recordError{
				{code: CodeInvalidDate, index: 1},
				{code: CodeInvalidDate, index: 2},
			}),
		},
		{
			name:   "bai2 signed amount is rejected before type-code negation",
			format: appport.StatementFormatBAI2,
			data:   []byte("01,R,O,1,260901,0000,USD,2/\n16,A1,195,-10.00,,,pst-1,/\n49,10.00,1,1/\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("01,R,O,1,260901,0000,USD,2/\n16,A1,195,-10.00,,,pst-1,/\n49,10.00,1,1/\n")

				return makeExpected(data, appport.StatementFormatBAI2, "A1", []appport.StatementLine{}, time.Time{}, time.Time{})
			}(),
			expectedError: newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 1}}),
		},
		{
			name:   "csv source account comes from the data row",
			format: appport.StatementFormatCSV,
			data:   []byte("date,account,amount,currency,reference\n2026-09-01,ACCT-CSV-01,10.00,USD,pst-csv\n"),
			expectedResult: func() appport.BankStatement {
				data := []byte("date,account,amount,currency,reference\n2026-09-01,ACCT-CSV-01,10.00,USD,pst-csv\n")

				return makeExpected(data, appport.StatementFormatCSV, "ACCT-CSV-01", []appport.StatementLine{
					{
						Reference:   "pst-csv",
						AmountMinor: 1000,
						AssetCode:   valueobject.AssetCode("USD"),
						BookedAt:    utcDate(1),
						Description: "",
						Type:        "",
						Raw:         "2026-09-01,ACCT-CSV-01,10.00,USD,pst-csv",
					},
				}, utcDate(1), utcDate(2))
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
