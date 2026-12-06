package statements_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	uberfx "go.uber.org/fx"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/infrastructure/statements"
)

// TestModule proves the statements module resolves Params into the application
// StatementParser port. fx.ValidateApp does not execute constructors, so no
// parsing work occurs.
func TestModule(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		options       []uberfx.Option
		expectedError error
	}

	testCases := []testCase{
		{
			name: "valid graph exposes statement parser port",
			options: []uberfx.Option{
				statements.Module(),
				uberfx.Provide(func() statements.Params { return statements.Params{} }),
				uberfx.Invoke(func(appport.StatementParser) {}),
			},
			expectedError: nil,
		},
		{
			name: "missing params fails validation",
			options: []uberfx.Option{
				statements.Module(),
				uberfx.Invoke(func(appport.StatementParser) {}),
			},
			expectedError: assert.AnError,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := uberfx.ValidateApp(tc.options...)
			if tc.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}
