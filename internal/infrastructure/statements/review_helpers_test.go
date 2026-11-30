package statements

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/kadekutama/go-template/internal/domain/entity"
)

func TestResolveCamtReference(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name                string
		entry               camtEntry
		expectedReference   string
		expectedDescription string
	}

	testCases := []testCase{
		{
			name: "account servicer reference wins",
			entry: camtEntry{
				Additional: "ntry info",
				Details: []camtTxDtls{{
					Refs:       camtRefs{AcctSvcrRef: "pst-primary"},
					Additional: "tx info",
				}},
			},
			expectedReference:   "pst-primary",
			expectedDescription: "ntry info",
		},
		{
			name: "tx detail additional information fallback",
			entry: camtEntry{
				Details: []camtTxDtls{{Additional: "tx fallback"}},
			},
			expectedReference:   "tx fallback",
			expectedDescription: "tx fallback",
		},
		{
			name: "entry additional information fallback",
			entry: camtEntry{
				Additional: "ntry fallback",
			},
			expectedReference:   "ntry fallback",
			expectedDescription: "ntry fallback",
		},
		{
			name: "whitespace-only candidates are absent",
			entry: camtEntry{
				Additional: " \t ",
				Details: []camtTxDtls{{
					Refs:       camtRefs{AcctSvcrRef: "   "},
					Additional: "\n",
				}},
			},
			expectedReference:   "",
			expectedDescription: "",
		},
		{
			name: "second detail supplies reference when first is blank",
			entry: camtEntry{
				Details: []camtTxDtls{
					{Refs: camtRefs{AcctSvcrRef: " "}},
					{Refs: camtRefs{AcctSvcrRef: "pst-second"}},
				},
			},
			expectedReference:   "pst-second",
			expectedDescription: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reference, description := resolveCamtReference(tc.entry)
			assert.Equal(t, tc.expectedReference, reference)
			assert.Equal(t, tc.expectedDescription, description)
		})
	}
}

func TestRejectSignedAmount(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		raw           string
		expectedError error
	}

	testCases := []testCase{
		{
			name:          "positive unsigned amount",
			raw:           "250.00",
			expectedError: nil,
		},
		{
			name:          "zero unsigned amount",
			raw:           "0",
			expectedError: nil,
		},
		{
			name:          "negative amount rejected",
			raw:           "-250.00",
			expectedError: entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:          "explicit plus rejected",
			raw:           "+250.00",
			expectedError: entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:          "signed amount with outer whitespace rejected",
			raw:           "  -250.00  ",
			expectedError: entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := rejectSignedAmount(tc.raw)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestParseCamtPeriod(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		period        camtPeriod
		expectedStart time.Time
		expectedEnd   time.Time
		expectedError error
	}

	testCases := []testCase{
		{
			name:          "no period is not an error",
			period:        camtPeriod{},
			expectedStart: time.Time{},
			expectedEnd:   time.Time{},
			expectedError: nil,
		},
		{
			name: "valid period",
			period: camtPeriod{
				From: "2026-09-01T00:00:00Z",
				To:   "2026-09-03T00:00:00Z",
			},
			expectedStart: utcDate(1),
			expectedEnd:   utcDate(3),
			expectedError: nil,
		},
		{
			name: "inverted period is an error",
			period: camtPeriod{
				From: "2026-09-03T00:00:00Z",
				To:   "2026-09-01T00:00:00Z",
			},
			expectedStart: time.Time{},
			expectedEnd:   time.Time{},
			expectedError: entity.NewError(CodeInvalidDate, msgInvalidDate),
		},
		{
			name: "malformed period is an error",
			period: camtPeriod{
				From: "not-a-date",
				To:   "2026-09-03T00:00:00Z",
			},
			expectedStart: time.Time{},
			expectedEnd:   time.Time{},
			expectedError: entity.NewError(CodeInvalidDate, msgInvalidDate),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			start, end, err := parseCamtPeriod(tc.period)
			assert.Equal(t, tc.expectedStart, start)
			assert.Equal(t, tc.expectedEnd, end)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestCsvAccount(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		rows           []csvRow
		columns        map[string]int
		expectedResult string
	}

	testCases := []testCase{
		{
			name: "account value from first data row",
			rows: []csvRow{
				{fields: []string{"2026-09-01", "ACCT-CSV-01"}, lineNum: 2},
				{fields: []string{"2026-09-02", "ACCT-CSV-01"}, lineNum: 3},
			},
			columns:        map[string]int{"date": 0, "account": 1},
			expectedResult: "ACCT-CSV-01",
		},
		{
			name: "blank first data row uses next value",
			rows: []csvRow{
				{fields: []string{"2026-09-01", "  "}, lineNum: 2},
				{fields: []string{"2026-09-02", "ACCT-CSV-02"}, lineNum: 3},
			},
			columns:        map[string]int{"date": 0, "account": 1},
			expectedResult: "ACCT-CSV-02",
		},
		{
			name: "missing column falls back to format label",
			rows: []csvRow{
				{fields: []string{"2026-09-01"}, lineNum: 2},
			},
			columns:        map[string]int{"date": 0},
			expectedResult: "csv",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			result := csvAccount(tc.rows, tc.columns)
			assert.Equal(t, tc.expectedResult, result)
		})
	}
}
