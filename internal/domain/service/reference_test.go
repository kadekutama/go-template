package service_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kadekutama/go-template/internal/domain/service"
)

func TestNormalizeReference(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		ref            string
		expectedResult string
	}

	testCases := []testCase{
		{
			name:           "empty reference",
			ref:            "",
			expectedResult: "",
		},
		{
			name:           "whitespace only",
			ref:            " \t\n ",
			expectedResult: "",
		},
		{
			name:           "already canonical is unchanged",
			ref:            "ref-exact",
			expectedResult: "ref-exact",
		},
		{
			name:           "outer whitespace trimmed",
			ref:            "  PAY-001  ",
			expectedResult: "PAY-001",
		},
		{
			name:           "internal runs collapsed",
			ref:            "PAY-   001",
			expectedResult: "PAY- 001",
		},
		{
			name:           "tabs and newlines collapse to one space",
			ref:            "pst\t\ntransfer-01",
			expectedResult: "pst transfer-01",
		},
		{
			name:           "case is preserved",
			ref:            "pay-001",
			expectedResult: "pay-001",
		},
		{
			name:           "uppercase reference is preserved",
			ref:            "PAY-001",
			expectedResult: "PAY-001",
		},
		{
			name:           "unicode whitespace trimmed",
			ref:            "\u00a0ref-1\u00a0",
			expectedResult: "ref-1",
		},
		{
			name:           "punctuation preserved",
			ref:            "  :20:STMT--01  ",
			expectedResult: ":20:STMT--01",
		},
		{
			name:           "long reference preserved",
			ref:            strings.Repeat("x", 256),
			expectedResult: strings.Repeat("x", 256),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := service.NormalizeReference(tc.ref)
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}
