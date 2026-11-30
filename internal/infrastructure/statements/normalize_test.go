package statements

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kadekutama/go-template/internal/domain/entity"
)

func TestParseMinorUnits(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		raw            string
		exponent       int
		expectedResult int64
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "zero amount",
			raw:            "0",
			exponent:       2,
			expectedResult: 0,
			expectedError:  nil,
		},
		{
			name:           "two decimals",
			raw:            "250.00",
			exponent:       2,
			expectedResult: 25000,
			expectedError:  nil,
		},
		{
			name:           "negative amount",
			raw:            "-75.00",
			exponent:       2,
			expectedResult: -7500,
			expectedError:  nil,
		},
		{
			name:           "explicit plus sign",
			raw:            "+1.50",
			exponent:       2,
			expectedResult: 150,
			expectedError:  nil,
		},
		{
			name:           "integer padded to exponent",
			raw:            "100",
			exponent:       2,
			expectedResult: 10000,
			expectedError:  nil,
		},
		{
			name:           "zero exponent asset",
			raw:            "1000",
			exponent:       0,
			expectedResult: 1000,
			expectedError:  nil,
		},
		{
			name:           "outer whitespace trimmed",
			raw:            " 250.00 ",
			exponent:       2,
			expectedResult: 25000,
			expectedError:  nil,
		},
		{
			name:           "empty value",
			raw:            "",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "whitespace only",
			raw:            "   ",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "bare sign",
			raw:            "-",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "missing whole digits",
			raw:            ".5",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "sign without whole digits",
			raw:            "+.5",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "scientific notation rejected",
			raw:            "1e3",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "non numeric characters",
			raw:            "12.3x",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "two decimal points",
			raw:            "1.2.3",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "fraction beyond exponent",
			raw:            "0.001",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeInvalidAmount, msgInvalidAmount),
		},
		{
			name:           "maximum int64 minor units",
			raw:            "92233720368547758.07",
			exponent:       2,
			expectedResult: math.MaxInt64,
			expectedError:  nil,
		},
		{
			name:           "positive overflow",
			raw:            "92233720368547758.08",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeAmountOverflow, msgAmountOverflow),
		},
		{
			name:           "minimum int64 minor units",
			raw:            "-92233720368547758.08",
			exponent:       2,
			expectedResult: math.MinInt64,
			expectedError:  nil,
		},
		{
			name:           "negative overflow",
			raw:            "-92233720368547758.09",
			exponent:       2,
			expectedResult: 0,
			expectedError:  entity.NewError(CodeAmountOverflow, msgAmountOverflow),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := parseMinorUnits(tc.raw, tc.exponent)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
