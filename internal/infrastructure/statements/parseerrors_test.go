package statements

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/kadekutama/go-template/internal/domain/entity"
)

func TestParseErrorsCodes(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		parseErrors    *StatementParseError
		expectedResult []string
	}

	testCases := []testCase{
		{
			name:           "codes in record order",
			parseErrors:    newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 2}, {code: CodeInvalidAsset, index: 3}}),
			expectedResult: []string{CodeInvalidAmount, CodeInvalidAsset},
		},
		{
			name:           "no records",
			parseErrors:    newStatementParseError(nil),
			expectedResult: []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := tc.parseErrors.Codes()
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestParseErrorsLen(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		parseErrors    *StatementParseError
		expectedResult int
	}

	testCases := []testCase{
		{
			name:           "two rejected records",
			parseErrors:    newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 1}, {code: CodeOrphanContinuation, index: 2}}),
			expectedResult: 2,
		},
		{
			name:           "no rejected records",
			parseErrors:    newStatementParseError(nil),
			expectedResult: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := tc.parseErrors.Len()
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestStatementParseErrorError(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		parseError     *StatementParseError
		expectedResult string
	}

	testCases := []testCase{
		{
			name:           "aggregate renders codes and positions only",
			parseError:     newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 2}, {code: CodeInvalidAsset, index: 3}}),
			expectedResult: CodeParseErrors + ": " + msgParseErrors + " (" + CodeInvalidAmount + "@2, " + CodeInvalidAsset + "@3)",
		},
		{
			name:           "empty aggregate renders base message",
			parseError:     newStatementParseError(nil),
			expectedResult: CodeParseErrors + ": " + msgParseErrors,
		},
		{
			name:           "nil receiver renders base message",
			parseError:     nil,
			expectedResult: CodeParseErrors + ": " + msgParseErrors,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := tc.parseError.Error()
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestStatementParseErrorErrors(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		parseError     *StatementParseError
		expectedResult []error
	}

	testCases := []testCase{
		{
			name:       "one typed error per rejected record",
			parseError: newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 2}, {code: CodeInvalidAsset, index: 3}}),
			expectedResult: []error{
				entity.NewError(CodeInvalidAmount, "record 2 rejected"),
				entity.NewError(CodeInvalidAsset, "record 3 rejected"),
			},
		},
		{
			name:           "nil receiver yields no errors",
			parseError:     nil,
			expectedResult: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := tc.parseError.Errors()
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestParseErrorsUnwrap(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		parseErrors    *StatementParseError
		expectedResult *entity.Error
	}

	testCases := []testCase{
		{
			name:           "aggregate unwraps to its typed base error",
			parseErrors:    newStatementParseError([]recordError{{code: CodeInvalidAmount, index: 1}}),
			expectedResult: entity.NewError(CodeParseErrors, msgParseErrors),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := tc.parseErrors.Unwrap()
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}
