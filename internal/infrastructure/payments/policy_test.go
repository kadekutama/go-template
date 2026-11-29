package payments

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/infrastructure/egress"
)

// TestPaymentProcessorPolicyFile proves the committed quota document parses
// into the four operations the adapter uses, with positive published budgets.
func TestPaymentProcessorPolicyFile(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		data           []byte
		expectedResult []egress.Policy
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "committed processor policy file",
			data: func() []byte {
				committed, err := os.ReadFile("../../../config/egress/payment-processor.yaml")
				require.NoError(t, err)

				return committed
			}(),
			expectedResult: []egress.Policy{
				{Provider: egressProvider, Operation: operationCharge, Budget: 100, Window: time.Minute, MaxWait: 5 * time.Second},
				{Provider: egressProvider, Operation: operationRefund, Budget: 100, Window: time.Minute, MaxWait: 5 * time.Second},
				{Provider: egressProvider, Operation: operationStatus, Budget: 300, Window: time.Minute, MaxWait: 5 * time.Second},
				{Provider: egressProvider, Operation: operationChallenge, Budget: 100, Window: time.Minute, MaxWait: 5 * time.Second},
			},
			expectedError: nil,
		},
		{
			name: "zero budget is rejected by the shared parser",
			data: []byte("policies:\n" +
				"  - provider: payment-processor\n" +
				"    operation: charge\n" +
				"    budget: 0\n" +
				"    window: 1m\n" +
				"    max_wait: 5s\n"),
			expectedResult: nil,
			expectedError:  entity.NewError(egress.CodeInvalidPolicy, "egress: budget must be positive"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := egress.ParsePolicies(tc.data)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
