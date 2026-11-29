package payments

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
)

func TestParseOutcome(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name             string
		body             []byte
		maxResponseBytes int64
		expectedResult   providerOutcome
		expectedError    error
	}

	testCases := []testCase{
		{
			name:             "captured charge",
			body:             []byte(`{"id":"pm_1","status":"captured","source":"sandbox","exemption":"low_value"}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID: "pm_1",
				status:     string(valueobject.PaymentCaptured),
				exemption:  "low_value",
			},
			expectedError: nil,
		},
		{
			name:             "authorized charge",
			body:             []byte(`{"id":"pm_2","status":"authorized"}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID: "pm_2",
				status:     string(valueobject.PaymentAuthorized),
			},
			expectedError: nil,
		},
		{
			name:             "nested challenge action",
			body:             []byte(`{"id":"pm_3","status":"requires_action","next_action":{"type":"3ds","return_url":"https://x/return","client_token":"tok"}}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID:     "pm_3",
				status:         string(valueobject.PaymentRequiresAction),
				returnURL:      "https://x/return",
				clientToken:    "tok",
				requiresAction: true,
			},
			expectedError: nil,
		},
		{
			name:             "flat challenge action",
			body:             []byte(`{"id":"pm_4","status":"requires_action","return_url":"https://y/return","client_token":"tok2"}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID:     "pm_4",
				status:         string(valueobject.PaymentRequiresAction),
				returnURL:      "https://y/return",
				clientToken:    "tok2",
				requiresAction: true,
			},
			expectedError: nil,
		},
		{
			name:             "final decline with code",
			body:             []byte(`{"id":"pm_5","status":"declined","decline_code":"insufficient_funds"}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID:  "pm_5",
				status:      string(valueobject.PaymentFailed),
				declineCode: "insufficient_funds",
			},
			expectedError: nil,
		},
		{
			name:             "pending settlement",
			body:             []byte(`{"id":"pm_6","status":"pending"}`),
			maxResponseBytes: 1024,
			expectedResult: providerOutcome{
				providerID: "pm_6",
				status:     string(valueobject.PaymentPendingSettle),
			},
			expectedError: nil,
		},
		{
			name:             "unknown status is rejected",
			body:             []byte(`{"id":"pm_7","status":"posted"}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "oversize body is rejected",
			body:             []byte(`{"id":"pm_8","status":"captured"}`),
			maxResponseBytes: 4,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "malformed body is rejected",
			body:             []byte(`{not-json`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "missing provider id is rejected",
			body:             []byte(`{"status":"captured"}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "challenge without return url is rejected",
			body:             []byte(`{"id":"pm_9","status":"requires_action","client_token":"tok"}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "decline without code is rejected",
			body:             []byte(`{"id":"pm_10","status":"failed"}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "captured with challenge flag is rejected",
			body:             []byte(`{"id":"pm_11","status":"captured","requires_action":true}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "final decline with challenge flag is rejected",
			body:             []byte(`{"id":"pm_12","status":"declined","decline_code":"card_declined","requires_action":true}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
		{
			name:             "challenge flag with only one challenge field is rejected",
			body:             []byte(`{"id":"pm_13","status":"requires_action","return_url":"https://x/return"}`),
			maxResponseBytes: 1024,
			expectedResult:   providerOutcome{},
			expectedError:    entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := parseOutcome(tc.body, tc.maxResponseBytes)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestLooksLikePAN(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		ref            string
		expectedResult bool
	}

	testCases := []testCase{
		{
			name:           "token reference",
			ref:            "tok_visa_4242",
			expectedResult: false,
		},
		{
			name:           "luhn valid card number",
			ref:            "4242424242424242",
			expectedResult: true,
		},
		{
			name:           "spaced card number",
			ref:            "4242 4242 4242 4242",
			expectedResult: true,
		},
		{
			name:           "dashed card number",
			ref:            "4242-4242-4242-4242",
			expectedResult: true,
		},
		{
			name:           "digit-only shape matches regardless of luhn",
			ref:            "4242424242424241",
			expectedResult: true,
		},
		{
			name:           "short digit run",
			ref:            "123456",
			expectedResult: false,
		},
		{
			name:           "empty reference",
			ref:            "",
			expectedResult: false,
		},
		{
			name:           "letters mixed into digits",
			ref:            "4242abcd42424242",
			expectedResult: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := looksLikePAN(tc.ref)
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestSettlementLag(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		method         valueobject.PaymentMethod
		expectedResult SettlementWindow
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "card T plus one to three",
			method:         valueobject.MethodCard,
			expectedResult: SettlementWindow{Min: 24 * time.Hour, Max: 72 * time.Hour},
			expectedError:  nil,
		},
		{
			name:           "ach T plus one to two",
			method:         valueobject.MethodACH,
			expectedResult: SettlementWindow{Min: 24 * time.Hour, Max: 48 * time.Hour},
			expectedError:  nil,
		},
		{
			name:           "wire same day",
			method:         valueobject.MethodWire,
			expectedResult: SettlementWindow{Min: 0, Max: 24 * time.Hour},
			expectedError:  nil,
		},
		{
			name:           "rtp real time",
			method:         valueobject.MethodRTP,
			expectedResult: SettlementWindow{Min: 0, Max: 0},
			expectedError:  nil,
		},
		{
			name:           "crypto registry default",
			method:         valueobject.MethodCrypto,
			expectedResult: SettlementWindow{Min: time.Hour, Max: time.Hour},
			expectedError:  nil,
		},
		{
			name:           "wallet registry default",
			method:         valueobject.MethodWallet,
			expectedResult: SettlementWindow{Min: time.Hour, Max: time.Hour},
			expectedError:  nil,
		},
		{
			name:           "empty method rejected",
			method:         valueobject.PaymentMethod(""),
			expectedResult: SettlementWindow{},
			expectedError:  entity.NewError(CodeSettlementUnsupported, msgSettlementUnsupported),
		},
		{
			name:           "unknown method rejected",
			method:         valueobject.PaymentMethod("CASH"),
			expectedResult: SettlementWindow{},
			expectedError:  entity.NewError(CodeSettlementUnsupported, msgSettlementUnsupported),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, _, _ := testParams(t, ModeSandbox, nil)
			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.SettlementLag(tc.method)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestToChargeResult(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		outcome        providerOutcome
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "challenge maps to requires action",
			outcome: providerOutcome{
				providerID:     "pm_1",
				status:         string(valueobject.PaymentRequiresAction),
				returnURL:      "https://x/return",
				clientToken:    "tok",
				exemption:      "low_value",
				requiresAction: true,
			},
			expectedResult: appport.ChargeResult{
				ProviderID:     "pm_1",
				Status:         string(valueobject.PaymentRequiresAction),
				RequiresAction: true,
				TraceID:        "pm_1",
				ReturnURL:      "https://x/return",
				ClientToken:    "tok",
				Exemption:      "low_value",
			},
			expectedError: nil,
		},
		{
			name: "decline maps to failed with code",
			outcome: providerOutcome{
				providerID:  "pm_2",
				status:      string(valueobject.PaymentFailed),
				declineCode: "card_declined",
			},
			expectedResult: appport.ChargeResult{
				ProviderID:  "pm_2",
				Status:      string(valueobject.PaymentFailed),
				TraceID:     "pm_2",
				DeclineCode: "card_declined",
			},
			expectedError: nil,
		},
		{
			name: "unparseable status is rejected",
			outcome: providerOutcome{
				providerID: "pm_3",
				status:     "POSTED",
			},
			expectedResult: appport.ChargeResult{},
			expectedError:  entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, err := toChargeResult(tc.outcome)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
