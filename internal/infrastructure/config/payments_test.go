package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/payments"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	mockapplication "github.com/kadekutama/go-template/test/mock/application"
	mockegress "github.com/kadekutama/go-template/test/mock/egress"
	mockresilience "github.com/kadekutama/go-template/test/mock/resilience"
)

func TestPaymentsConfigAPIKey(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		paymentsConfig PaymentsConfig
		lookup         func(string) (string, bool)
		expectedResult string
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "live credential is resolved",
			paymentsConfig: PaymentsConfig{Mode: payments.ModeLive, APIKeyEnv: "PAYMENT_PROCESSOR_API_KEY"},
			lookup: func(name string) (string, bool) {
				if name == "PAYMENT_PROCESSOR_API_KEY" {
					return "resolved-secret", true
				}

				return "", false
			},
			expectedResult: "resolved-secret",
			expectedError:  nil,
		},
		{
			name:           "sandbox requires no credential",
			paymentsConfig: PaymentsConfig{Mode: payments.ModeSandbox, APIKeyEnv: "PAYMENT_PROCESSOR_API_KEY"},
			lookup: func(string) (string, bool) {
				return "", false
			},
			expectedResult: "",
			expectedError:  nil,
		},
		{
			name:           "nil lookup fails closed",
			paymentsConfig: PaymentsConfig{Mode: payments.ModeLive, APIKeyEnv: "PAYMENT_PROCESSOR_API_KEY"},
			lookup:         nil,
			expectedResult: "",
			expectedError:  entity.NewError(payments.CodeInvalidConfig, "payments: environment lookup is required"),
		},
		{
			name:           "invalid environment name fails closed",
			paymentsConfig: PaymentsConfig{Mode: payments.ModeLive, APIKeyEnv: "bad-name"},
			lookup: func(string) (string, bool) {
				return "resolved-secret", true
			},
			expectedResult: "",
			expectedError:  entity.NewError(payments.CodeInvalidConfig, "payments: api_key_env must be an uppercase environment variable name"),
		},
		{
			name:           "unset credential fails closed",
			paymentsConfig: PaymentsConfig{Mode: payments.ModeLive, APIKeyEnv: "PAYMENT_PROCESSOR_API_KEY"},
			lookup: func(string) (string, bool) {
				return "", false
			},
			expectedResult: "",
			expectedError:  entity.NewError(payments.CodeInvalidConfig, "payments: provider api key is not configured"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := tc.paymentsConfig.APIKey(tc.lookup)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestPaymentsConfigSettlementWindows(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		paymentsConfig PaymentsConfig
		expectedResult map[valueobject.PaymentMethod]payments.SettlementWindow
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "base defaults match money flow section 5",
			paymentsConfig: PaymentsConfig{Settlement: PaymentsSettlementConfig{
				Card:   SettlementWindowConfig{MinHours: 24, MaxHours: 72},
				ACH:    SettlementWindowConfig{MinHours: 24, MaxHours: 48},
				Wire:   SettlementWindowConfig{MinHours: 0, MaxHours: 24},
				RTP:    SettlementWindowConfig{MinHours: 0, MaxHours: 0},
				Crypto: SettlementWindowConfig{MinHours: 1, MaxHours: 1},
				Wallet: SettlementWindowConfig{MinHours: 1, MaxHours: 1},
			}},
			expectedResult: map[valueobject.PaymentMethod]payments.SettlementWindow{
				valueobject.MethodCard:   {Min: 24 * time.Hour, Max: 72 * time.Hour},
				valueobject.MethodACH:    {Min: 24 * time.Hour, Max: 48 * time.Hour},
				valueobject.MethodWire:   {Min: 0, Max: 24 * time.Hour},
				valueobject.MethodRTP:    {Min: 0, Max: 0},
				valueobject.MethodCrypto: {Min: time.Hour, Max: time.Hour},
				valueobject.MethodWallet: {Min: time.Hour, Max: time.Hour},
			},
			expectedError: nil,
		},
		{
			name: "operator override is honored",
			paymentsConfig: PaymentsConfig{Settlement: PaymentsSettlementConfig{
				Card: SettlementWindowConfig{MinHours: 48, MaxHours: 96},
			}},
			expectedResult: map[valueobject.PaymentMethod]payments.SettlementWindow{
				valueobject.MethodCard:   {Min: 48 * time.Hour, Max: 96 * time.Hour},
				valueobject.MethodACH:    {Min: 0, Max: 0},
				valueobject.MethodWire:   {Min: 0, Max: 0},
				valueobject.MethodRTP:    {Min: 0, Max: 0},
				valueobject.MethodCrypto: {Min: 0, Max: 0},
				valueobject.MethodWallet: {Min: 0, Max: 0},
			},
			expectedError: nil,
		},
		{
			name: "inverted window fails closed",
			paymentsConfig: PaymentsConfig{Settlement: PaymentsSettlementConfig{
				Card: SettlementWindowConfig{MinHours: 72, MaxHours: 24},
			}},
			expectedResult: nil,
			expectedError: entity.NewError(payments.CodeInvalidConfig,
				"payments: settlement window for CARD has min_hours greater than max_hours"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := tc.paymentsConfig.SettlementWindows()
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

// TestLoadPaymentsSettlementIntoProcessor proves the loader-to-adapter path:
// config.Load → SettlementWindows → NewProcessor → SettlementLag. Each of the
// four target functions returns (value, error), and both values are asserted
// exactly once per case.
func TestLoadPaymentsSettlementIntoProcessor(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		method         valueobject.PaymentMethod
		expectedResult payments.SettlementWindow
	}

	testCases := []testCase{
		{
			name:           "card base window",
			method:         valueobject.MethodCard,
			expectedResult: payments.SettlementWindow{Min: 24 * time.Hour, Max: 72 * time.Hour},
		},
		{
			name:           "ach base window",
			method:         valueobject.MethodACH,
			expectedResult: payments.SettlementWindow{Min: 24 * time.Hour, Max: 48 * time.Hour},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := Load(repoConfig("config.yaml"))
			require.NoError(t, err)

			windows, err := cfg.Payments.SettlementWindows()
			require.NoError(t, err)

			policy := payments.MethodPolicy{
				Timeout: time.Second,
				Retry: kernelres.RetryPolicy{
					MaxAttempts:    1,
					InitialBackoff: time.Millisecond,
					MaxBackoff:     time.Millisecond,
					Multiplier:     1,
				},
				Breaker: mockresilience.NewMockBreaker(t),
			}

			methods := make(map[valueobject.PaymentMethod]payments.MethodPolicy)
			for _, method := range []valueobject.PaymentMethod{
				valueobject.MethodACH,
				valueobject.MethodWire,
				valueobject.MethodRTP,
				valueobject.MethodCard,
				valueobject.MethodCrypto,
				valueobject.MethodWallet,
			} {
				methods[method] = policy
			}

			params := payments.Params{
				Mode:             payments.ModeSandbox,
				BaseURL:          "https://processor.example",
				Source:           "test-processor",
				ChargePath:       "/v1/payment_intents",
				RefundPath:       "/v1/refunds",
				StatusPath:       "/v1/payment_intents/status",
				ChallengePath:    "/v1/payment_intents/challenge",
				WebhookPath:      "/v1/webhooks/processor",
				MaxResponseBytes: 1024,
				WebhookSecrets:   []string{"webhook-secret"},
				WebhookTolerance: time.Minute,
				Egress:           mockegress.NewMockWaiter(t),
				Clock:            &mockapplication.MockClock{},
				Methods:          methods,
				Settlements:      windows,
				DefaultPolicy:    policy,
			}

			processor, err := payments.NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.SettlementLag(tc.method)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.NoError(t, err)
		})
	}
}
