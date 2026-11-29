package payments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/egress"
	"github.com/kadekutama/go-template/internal/infrastructure/httpclient"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	mockapplication "github.com/kadekutama/go-template/test/mock/application"
	mockegress "github.com/kadekutama/go-template/test/mock/egress"
	mockhttpclient "github.com/kadekutama/go-template/test/mock/httpclient"
	mockresilience "github.com/kadekutama/go-template/test/mock/resilience"
	mocksleep "github.com/kadekutama/go-template/test/mock/sleep"
)

func testRetryPolicy(attempts int) kernelres.RetryPolicy {
	return kernelres.RetryPolicy{
		MaxAttempts:    attempts,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     time.Millisecond,
		Multiplier:     1,
	}
}

func defaultSettlements() map[valueobject.PaymentMethod]SettlementWindow {
	return map[valueobject.PaymentMethod]SettlementWindow{
		valueobject.MethodCard:   {Min: 24 * time.Hour, Max: 72 * time.Hour},
		valueobject.MethodACH:    {Min: 24 * time.Hour, Max: 48 * time.Hour},
		valueobject.MethodWire:   {Min: 0, Max: 24 * time.Hour},
		valueobject.MethodRTP:    {Min: 0, Max: 0},
		valueobject.MethodCrypto: {Min: time.Hour, Max: time.Hour},
		valueobject.MethodWallet: {Min: time.Hour, Max: time.Hour},
	}
}

func testParams(t *testing.T, mode string, doer httpclient.Doer) (
	Params, *mockegress.MockWaiter, *mockresilience.MockBreaker,
) {
	t.Helper()

	egressWaiter := mockegress.NewMockWaiter(t)
	breaker := mockresilience.NewMockBreaker(t)
	clock := &mockapplication.MockClock{}

	policy := MethodPolicy{Timeout: time.Second, Retry: testRetryPolicy(1), Breaker: breaker}
	methods := map[valueobject.PaymentMethod]MethodPolicy{
		valueobject.MethodACH:    policy,
		valueobject.MethodWire:   policy,
		valueobject.MethodRTP:    policy,
		valueobject.MethodCard:   policy,
		valueobject.MethodCrypto: policy,
		valueobject.MethodWallet: policy,
	}

	return Params{
		Mode:             mode,
		BaseURL:          "https://api.payment.example",
		APIKey:           "test-key",
		Source:           "test-processor",
		ChargePath:       "/v1/payment_intents",
		RefundPath:       "/v1/refunds",
		StatusPath:       "/v1/payment_intents/status",
		ChallengePath:    "/v1/payment_intents/challenge",
		WebhookPath:      "/v1/webhooks/processor",
		MaxResponseBytes: 4096,
		WebhookSecrets:   []string{"webhook-secret"},
		WebhookTolerance: time.Minute,
		HTTPClient:       doer,
		Egress:           egressWaiter,
		Clock:            clock,
		Sleeper:          nil,
		RetrySleep:       func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		Methods:          methods,
		Settlements:      defaultSettlements(),
		DefaultPolicy:    policy,
	}, egressWaiter, breaker
}

func allowBreaker(breaker *mockresilience.MockBreaker) {
	breaker.EXPECT().State().Return(kernelres.StateClosed).Maybe()
	breaker.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _, _ string, fn func(context.Context) error) error {
			return fn(ctx)
		}).Maybe()
}

func httpResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    req,
	}
}

func scriptDoer(t *testing.T, responses []httpStatusBody) *mockhttpclient.MockDoer {
	t.Helper()

	doer := mockhttpclient.NewMockDoer(t)
	for _, response := range responses {
		doer.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
			return httpResponse(req, response.statusCode, response.body), nil
		}).Once()
	}

	return doer
}

type httpStatusBody struct {
	statusCode int
	body       string
}

func baseCharge() appport.ChargeRequest {
	return appport.ChargeRequest{
		TenantID:       valueobject.TenantID("tenant-1"),
		IntentID:       "intent-1",
		AmountMinor:    10000,
		AssetCode:      valueobject.AssetCode("USD"),
		Method:         valueobject.MethodCard,
		InstrumentRef:  "tok_visa",
		IdempotencyKey: "idem-1",
		Timeout:        time.Second,
	}
}

func TestValidateCharge(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		req           appport.ChargeRequest
		expectedError error
	}

	testCases := []testCase{
		{
			name:          "valid charge",
			req:           baseCharge(),
			expectedError: nil,
		},
		{
			name: "empty tenant",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.TenantID = valueobject.TenantID("  ")

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "empty intent",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.IntentID = ""

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "zero amount",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.AmountMinor = 0

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "negative amount",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.AmountMinor = -1

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "maximum int64 amount is accepted",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.AmountMinor = math.MaxInt64

				return r
			}(),
			expectedError: nil,
		},
		{
			name: "blank asset",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.AssetCode = valueobject.AssetCode("")

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "unknown method",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.Method = valueobject.PaymentMethod("CASH")

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "raw PAN instrument is rejected",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.InstrumentRef = "4242424242424242"

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "blank instrument is rejected",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.InstrumentRef = " "

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "empty idempotency key",
			req: func() appport.ChargeRequest {
				r := baseCharge()
				r.IdempotencyKey = ""

				return r
			}(),
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := validateCharge(tc.req)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestValidateRefund(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		req           appport.RefundChargeRequest
		expectedError error
	}

	testCases := []testCase{
		{
			name: "valid refund",
			req: appport.RefundChargeRequest{
				TenantID:       valueobject.TenantID("tenant-1"),
				ProviderID:     "pm_1",
				AmountMinor:    100,
				IdempotencyKey: "refund-1",
				Timeout:        time.Second,
			},
			expectedError: nil,
		},
		{
			name: "zero amount",
			req: appport.RefundChargeRequest{
				TenantID:       valueobject.TenantID("tenant-1"),
				ProviderID:     "pm_1",
				IdempotencyKey: "refund-1",
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "missing provider id",
			req: appport.RefundChargeRequest{
				TenantID:       valueobject.TenantID("tenant-1"),
				AmountMinor:    100,
				IdempotencyKey: "refund-1",
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "empty tenant",
			req: appport.RefundChargeRequest{
				ProviderID:     "pm_1",
				AmountMinor:    100,
				IdempotencyKey: "refund-1",
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "empty idempotency key",
			req: appport.RefundChargeRequest{
				TenantID:    valueobject.TenantID("tenant-1"),
				ProviderID:  "pm_1",
				AmountMinor: 100,
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := validateRefund(tc.req)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestEffectiveTimeout(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		requested      time.Duration
		configured     time.Duration
		expectedResult time.Duration
	}

	testCases := []testCase{
		{
			name:           "requested is tighter",
			requested:      100 * time.Millisecond,
			configured:     time.Second,
			expectedResult: 100 * time.Millisecond,
		},
		{
			name:           "configured is tighter",
			requested:      5 * time.Second,
			configured:     time.Second,
			expectedResult: time.Second,
		},
		{
			name:           "zero requested falls back",
			requested:      0,
			configured:     time.Second,
			expectedResult: time.Second,
		},
		{
			name:           "negative requested falls back",
			requested:      -time.Second,
			configured:     time.Second,
			expectedResult: time.Second,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := effectiveTimeout(tc.requested, tc.configured)
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}

func TestProcessorCharge(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name              string
		mode              string
		doerResponse      func(t *testing.T) httpclient.Doer
		idempotencyKey    string
		expectedResult    appport.ChargeResult
		expectedError     error
		expectedWaitCalls int
	}

	testCases := []testCase{
		{
			name:           "sandbox approve",
			mode:           ModeSandbox,
			idempotencyKey: "idem-approve-approve",
			expectedResult: appport.ChargeResult{
				ProviderID: "sandbox_idem_approve_approve",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "sandbox_idem_approve_approve",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name:           "sandbox challenge",
			mode:           ModeSandbox,
			idempotencyKey: "idem-challenge",
			expectedResult: appport.ChargeResult{
				ProviderID:     "sandbox_idem_challenge",
				Status:         string(valueobject.PaymentRequiresAction),
				RequiresAction: true,
				TraceID:        "sandbox_idem_challenge",
				ReturnURL:      "https://sandbox.local/3ds/return",
				ClientToken:    "sandbox-client-token",
				Exemption:      "low_value",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name:           "sandbox insufficient funds decline",
			mode:           ModeSandbox,
			idempotencyKey: "idem-insufficient",
			expectedResult: appport.ChargeResult{
				ProviderID:  "sandbox_idem_insufficient",
				Status:      string(valueobject.PaymentFailed),
				TraceID:     "sandbox_idem_insufficient",
				DeclineCode: "insufficient_funds",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name: "live provider approve",
			mode: ModeLive,
			doerResponse: func(t *testing.T) httpclient.Doer {
				t.Helper()

				return scriptDoer(t, []httpStatusBody{
					{statusCode: 200, body: `{"id":"pm_live","status":"captured"}`},
				})
			},
			idempotencyKey: "idem-live",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_live",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_live",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name: "live http 402 decline carries decline code",
			mode: ModeLive,
			doerResponse: func(t *testing.T) httpclient.Doer {
				t.Helper()

				return scriptDoer(t, []httpStatusBody{
					{statusCode: 402, body: `{"id":"pm_decl","status":"declined","decline_code":"insufficient_funds"}`},
				})
			},
			idempotencyKey: "idem-decline",
			expectedResult: appport.ChargeResult{
				ProviderID:  "pm_decl",
				Status:      string(valueobject.PaymentFailed),
				TraceID:     "pm_decl",
				DeclineCode: "insufficient_funds",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var doer httpclient.Doer
			if tc.doerResponse != nil {
				doer = tc.doerResponse(t)
			}

			params, egressWaiter, breaker := testParams(t, tc.mode, doer)
			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(nil).Times(tc.expectedWaitCalls)

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			req := baseCharge()
			req.IdempotencyKey = tc.idempotencyKey
			actualResult, err := processor.Charge(context.Background(), req)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			egressWaiter.AssertNumberOfCalls(t, "Wait", tc.expectedWaitCalls)
		})
	}
}

func TestProcessorChargeFailClosed(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name            string
		egressError     error
		breakerOpen     bool
		expectedError   error
		expectedDoCalls int
	}

	testCases := []testCase{
		{
			name:            "egress denial performs no provider call",
			egressError:     entity.NewError("EGRESS_DENIED", "denied"),
			expectedError:   entity.NewError(CodeEgressUnavailable, msgEgressFailed+" (EGRESS_DENIED)"),
			expectedDoCalls: 0,
		},
		{
			name:            "breaker open performs no permit or provider call",
			breakerOpen:     true,
			expectedError:   entity.NewError(CodeProviderUnavailable, msgBreakerOpen),
			expectedDoCalls: 0,
		},
		{
			name: "egress cancellation propagates unchanged",
			egressError: errors.Join(
				entity.NewError(egress.CodeContextCanceled, "egress: wait context ended before admission"),
				context.Canceled,
			),
			expectedError:   context.Canceled,
			expectedDoCalls: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := mockhttpclient.NewMockDoer(t)
			params, egressWaiter, breaker := testParams(t, ModeLive, doer)

			if tc.breakerOpen {
				breaker.EXPECT().State().Return(kernelres.StateOpen).Once()
			} else {
				breaker.EXPECT().State().Return(kernelres.StateClosed).Once()
				egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(tc.egressError).Once()
			}

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.Charge(context.Background(), baseCharge())
			assert.Equal(t, appport.ChargeResult{}, actualResult)
			assert.Equal(t, tc.expectedError, err)
			doer.AssertNumberOfCalls(t, "Do", tc.expectedDoCalls)

			if tc.breakerOpen {
				egressWaiter.AssertNotCalled(t, "Wait", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func TestProcessorTimeoutIsOutcomeUnknown(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		idempotencyKey string
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "scripted timeout never blind retries",
			idempotencyKey: "idem-timeout",
			expectedResult: appport.ChargeResult{},
			expectedError:  entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, egressWaiter, breaker := testParams(t, ModeSandbox, nil)
			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(nil).Once()

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			req := baseCharge()
			req.IdempotencyKey = tc.idempotencyKey
			actualResult, err := processor.Charge(context.Background(), req)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			egressWaiter.AssertNumberOfCalls(t, "Wait", 1)
		})
	}
}

func TestProcessorRetry(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		responses      []httpStatusBody
		expectedResult appport.ChargeResult
		expectedError  error
		expectedWaits  int
	}

	testCases := []testCase{
		{
			name: "two server errors then success",
			responses: []httpStatusBody{
				{statusCode: 500, body: ""},
				{statusCode: 500, body: ""},
				{statusCode: 200, body: `{"id":"pm_retry","status":"captured"}`},
			},
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_retry",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_retry",
			},
			expectedError: nil,
			expectedWaits: 3,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := scriptDoer(t, tc.responses)

			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			for _, method := range []valueobject.PaymentMethod{valueobject.MethodCard} {
				policy := params.Methods[method]
				policy.Retry = testRetryPolicy(3)
				params.Methods[method] = policy
			}

			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(nil).Times(tc.expectedWaits)

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.Charge(context.Background(), baseCharge())
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			egressWaiter.AssertNumberOfCalls(t, "Wait", tc.expectedWaits)
			doer.AssertNumberOfCalls(t, "Do", tc.expectedWaits)
		})
	}
}

func TestProcessorOtherOperations(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		operation      string
		call           func(*Processor) (appport.ChargeResult, error)
		body           string
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name:      "refund charged back to provider",
			operation: operationRefund,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.RefundCharge(context.Background(), appport.RefundChargeRequest{
					TenantID:       valueobject.TenantID("tenant-1"),
					ProviderID:     "pm_refund",
					AmountMinor:    100,
					IdempotencyKey: "refund-1",
					Timeout:        time.Second,
				})
			},
			body: `{"id":"pm_refund","status":"succeeded"}`,
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_refund",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_refund",
			},
			expectedError: nil,
		},
		{
			name:      "status resolves unknown outcome",
			operation: operationStatus,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.GetStatus(context.Background(), valueobject.TenantID("tenant-1"), "idem-timeout", time.Second)
			},
			body: `{"id":"pm_status","status":"captured"}`,
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_status",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_status",
			},
			expectedError: nil,
		},
		{
			name:      "challenge completion is idempotent",
			operation: operationChallenge,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					TenantID:   valueobject.TenantID("tenant-1"),
					ProviderID: "pm_challenge",
					Succeeded:  true,
					Timeout:    time.Second,
				})
			},
			body: `{"id":"pm_challenge","status":"captured"}`,
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_challenge",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_challenge",
			},
			expectedError: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := scriptDoer(t, []httpStatusBody{{statusCode: 200, body: tc.body}})
			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, tc.operation).Return(nil).Once()

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := tc.call(processor)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			egressWaiter.AssertNumberOfCalls(t, "Wait", 1)
		})
	}
}

func TestNewProcessorRejectsInvalidParams(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		mutate        func(Params) Params
		expectedError error
	}

	testCases := []testCase{
		{
			name:          "valid params",
			mutate:        func(p Params) Params { return p },
			expectedError: nil,
		},
		{
			name: "missing egress",
			mutate: func(p Params) Params {
				p.Egress = nil

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: egress limiter is required"),
		},
		{
			name: "missing live credential",
			mutate: func(p Params) Params {
				p.Mode = ModeLive
				p.APIKey = ""
				p.HTTPClient = &http.Client{}

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: provider api key is required in live mode"),
		},
		{
			name: "invalid mode",
			mutate: func(p Params) Params {
				p.Mode = "other"

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: params are invalid: payments: invalid params (1 violation(s)): Mode: rule \"oneof\" on value other: validation violation"),
		},
		{
			name: "zero timeout",
			mutate: func(p Params) Params {
				policy := p.DefaultPolicy
				policy.Timeout = 0
				p.DefaultPolicy = policy

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: default policy requires a positive timeout"),
		},
		{
			name: "invalid retry policy",
			mutate: func(p Params) Params {
				policy := p.DefaultPolicy
				policy.Retry = kernelres.RetryPolicy{}
				p.DefaultPolicy = policy

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: default policy has an invalid retry policy"),
		},
		{
			name: "missing settlement window for a rail",
			mutate: func(p Params) Params {
				delete(p.Settlements, valueobject.MethodCard)

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: missing settlement window for method CARD"),
		},
		{
			name: "inverted settlement window",
			mutate: func(p Params) Params {
				p.Settlements[valueobject.MethodCard] = SettlementWindow{Min: 72 * time.Hour, Max: 24 * time.Hour}

				return p
			},
			expectedError: entity.NewError(CodeInvalidConfig, "payments: settlement window for method CARD is inverted"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, _, _ := testParams(t, ModeSandbox, nil)

			processor, err := NewProcessor(tc.mutate(params))
			if tc.expectedError == nil {
				assert.NotNil(t, processor)
				assert.NoError(t, err)
			} else {
				assert.Nil(t, processor)
				assert.Equal(t, tc.expectedError, err)
			}
		})
	}
}

func TestSandboxLatency(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		latency        time.Duration
		expectedResult providerResponse
		expectedError  error
	}

	testCases := []testCase{
		{
			name:    "configured latency is applied through the sleeper",
			latency: 25 * time.Millisecond,
			expectedResult: providerResponse{
				statusCode: http.StatusOK,
				body:       []byte(`{"id":"sandbox_idem_approve","status":"captured","source":"sandbox","requires_action":false}`),
			},
			expectedError: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sleeper := mocksleep.NewMockSleeper(t)
			sleeper.EXPECT().Sleep(mock.Anything, tc.latency).Return(nil).Once()

			provider := &sandboxProvider{source: "sandbox", latency: tc.latency, sleeper: sleeper}
			actualResult, err := provider.Do(context.Background(), providerRequest{
				operation:      operationCharge,
				idempotencyKey: "idem-approve",
			})
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			sleeper.AssertNumberOfCalls(t, "Sleep", 1)
		})
	}
}

func TestRedaction(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		statusCode     int
		body           string
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name:           "provider rejection never echoes body key or pan",
			statusCode:     http.StatusPaymentRequired,
			body:           `{"error":"key=secret-value pan=4242424242424242","decline_code":"card_declined"}`,
			expectedResult: appport.ChargeResult{},
			expectedError:  entity.NewError(CodeProviderRejected, msgProviderRejected),
		},
		{
			name:           "unusable payload never echoes raw body",
			statusCode:     http.StatusOK,
			body:           `{"id":"pm_x","status":"posted","secret":"secret-value"}`,
			expectedResult: appport.ChargeResult{},
			expectedError:  entity.NewError(CodeInvalidResponse, msgResponseRead),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := scriptDoer(t, []httpStatusBody{{statusCode: tc.statusCode, body: tc.body}})
			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(nil).Once()

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.Charge(context.Background(), baseCharge())
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

var errUncodedEgress = errors.New("uncoded egress failure")

func TestEgressFailureRedaction(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		err            error
		expectedResult error
	}

	testCases := []testCase{
		{
			name:           "coded egress failure keeps only the safe token",
			err:            entity.NewError("SECRET_CODE", "https://vendor?key=secret-value&pan=4242424242424242"),
			expectedResult: entity.NewError(CodeEgressUnavailable, msgEgressFailed+" (SECRET_CODE)"),
		},
		{
			name:           "uncoded failure uses the generic message",
			err:            fmt.Errorf("%w: https://vendor?key=secret-value", errUncodedEgress),
			expectedResult: entity.NewError(CodeEgressUnavailable, msgEgressFailed),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult := egressFailure(tc.err)
			assert.Equal(t, tc.expectedResult, actualResult)
		})
	}
}
