package statements

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
)

func TestNewParser(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		params         Params
		expectedResult *Parser
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "valid params",
			params: func() Params {
				return Params{
					Registry:      testRegistry(t),
					ParserVersion: "test-v1",
					MaxInputBytes: 1024,
				}
			}(),
			expectedResult: &Parser{params: Params{
				Registry:      testRegistry(t),
				ParserVersion: "test-v1",
				MaxInputBytes: 1024,
			}},
			expectedError: nil,
		},
		{
			name: "missing registry",
			params: Params{
				Registry:      nil,
				ParserVersion: "test-v1",
				MaxInputBytes: 1024,
			},
			expectedResult: nil,
			expectedError:  entity.NewError(CodeInvalidConfig, msgInvalidConfig+": asset registry is required"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			result, err := NewParser(tc.params)
			assert.Equal(t, tc.expectedResult, result)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestParseFailClosed(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		ctx            context.Context
		format         appport.StatementFormat
		data           []byte
		maxBytes       int64
		expectedResult appport.BankStatement
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "nil data",
			ctx:            context.Background(),
			format:         appport.StatementFormatCSV,
			data:           nil,
			maxBytes:       1024,
			expectedResult: appport.BankStatement{},
			expectedError:  entity.NewError(CodeEmptyInput, msgEmptyInput),
		},
		{
			name:           "whitespace only data",
			ctx:            context.Background(),
			format:         appport.StatementFormatCSV,
			data:           []byte("  \n\t "),
			maxBytes:       1024,
			expectedResult: appport.BankStatement{},
			expectedError:  entity.NewError(CodeEmptyInput, msgEmptyInput),
		},
		{
			name:           "oversized data",
			ctx:            context.Background(),
			format:         appport.StatementFormatCSV,
			data:           []byte("date,amount,currency,reference\n"),
			maxBytes:       4,
			expectedResult: appport.BankStatement{},
			expectedError:  entity.NewError(CodeInputTooLarge, msgInputTooLarge),
		},
		{
			name:           "unsupported format",
			ctx:            context.Background(),
			format:         appport.StatementFormat("mt940"),
			data:           []byte("date,amount,currency,reference\n"),
			maxBytes:       1024,
			expectedResult: appport.BankStatement{},
			expectedError:  entity.NewError(CodeUnsupportedFormat, msgUnsupportedFormat),
		},
		{
			name:           "empty format",
			ctx:            context.Background(),
			format:         appport.StatementFormat(""),
			data:           []byte("date,amount,currency,reference\n"),
			maxBytes:       1024,
			expectedResult: appport.BankStatement{},
			expectedError:  entity.NewError(CodeUnsupportedFormat, msgUnsupportedFormat),
		},
		{
			name: "cancelled context",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()

				return ctx
			}(),
			format:         appport.StatementFormatCSV,
			data:           []byte("date,amount,currency,reference\n"),
			maxBytes:       1024,
			expectedResult: appport.BankStatement{},
			expectedError:  context.Canceled,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params := testParams(t)
			params.MaxInputBytes = tc.maxBytes
			parser, setupErr := NewParser(params)
			assert.NoError(t, setupErr)

			statement, err := parser.Parse(tc.ctx, tc.format, tc.data)
			assert.Equal(t, tc.expectedResult, statement)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
