package payments_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	uberfx "go.uber.org/fx"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/infrastructure/payments"
)

// TestModule proves the payments module resolves Params into the application
// PaymentProcessor port. fx.ValidateApp does not execute constructors, so no
// provider call, permit, or webhook verification occurs.
func TestModule(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name    string
		options []uberfx.Option
	}

	testCases := []testCase{
		{
			name: "valid graph exposes payment processor port",
			options: []uberfx.Option{
				payments.Module(),
				uberfx.Provide(func() payments.Params { return payments.Params{} }),
				uberfx.Invoke(func(appport.PaymentProcessor) {}),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := uberfx.ValidateApp(tc.options...)
			assert.NoError(t, err)
		})
	}
}

func TestModuleMissingParams(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name    string
		options []uberfx.Option
	}

	testCases := []testCase{
		{
			name: "missing params fails validation",
			options: []uberfx.Option{
				payments.Module(),
				uberfx.Invoke(func(appport.PaymentProcessor) {}),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := uberfx.ValidateApp(tc.options...)
			assert.Error(t, err)
		})
	}
}
