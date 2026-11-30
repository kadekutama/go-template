package fixtures

// StatementFixture is a deterministic bank-statement seed for parser tests.
type StatementFixture struct {
	StatementID string
	Format      string
	Raw         string
}

// Statements returns stable statement seeds across supported formats.
func Statements() []StatementFixture {
	return []StatementFixture{
		{
			StatementID: "stmt-test-csv-01",
			Format:      "CSV",
			Raw:         "date,amount,currency,reference\n2026-09-01,250.00,USD,pst-test-transfer-01\n",
		},
		{
			StatementID: "stmt-test-camt053-01",
			Format:      "camt.053",
			Raw:         `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.02"><BkToCstmrStmt><Stmt><Id>STMT-01</Id><Acct><Id><IBAN>DE89370400440532013000</IBAN></Id></Acct><Ntry><Amt Ccy="USD">250.00</Amt><CdtDbtInd>DEBT</CdtDbtInd><BookgDt><Dt>2026-09-01</Dt></BookgDt><AddtlTxInf>pst-test-transfer-01</AddtlTxInf></Ntry></Stmt></BkToCstmrStmt></Document>`,
		},
	}
}
