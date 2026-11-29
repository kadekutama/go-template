package payments

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/httpclient"
	"github.com/kadekutama/go-template/internal/infrastructure/webhook"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	mockhttpclient "github.com/kadekutama/go-template/test/mock/httpclient"
)

func responseWithBody(req *http.Request, status int, body io.ReadCloser) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Body:       body,
		Header:     make(http.Header),
		Request:    req,
	}
}

func TestProviderReadFailures(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name string
		doer func(t *testing.T) *mockhttpclient.MockDoer

		expectedResult    appport.ChargeResult
		expectedError     error
		expectedDoCalls   int
		expectedWaitCalls int
	}

	testCases := []testCase{
		{
			name: "deadline from Do is terminal outcome unknown",
			doer: func(t *testing.T) *mockhttpclient.MockDoer {
				t.Helper()

				doer := mockhttpclient.NewMockDoer(t)
				doer.EXPECT().Do(mock.Anything).Return(nil, context.DeadlineExceeded).Once()

				return doer
			},
			expectedResult:    appport.ChargeResult{},
			expectedError:     entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut),
			expectedDoCalls:   1,
			expectedWaitCalls: 1,
		},
		{
			name: "deadline while reading body is terminal outcome unknown",
			doer: func(t *testing.T) *mockhttpclient.MockDoer {
				t.Helper()

				doer := mockhttpclient.NewMockDoer(t)
				doer.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
					return responseWithBody(req, http.StatusOK, io.NopCloser(iotest.ErrReader(context.DeadlineExceeded))), nil
				}).Once()

				return doer
			},
			expectedResult:    appport.ChargeResult{},
			expectedError:     entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut),
			expectedDoCalls:   1,
			expectedWaitCalls: 1,
		},
		{
			name: "caller cancellation while reading body propagates",
			doer: func(t *testing.T) *mockhttpclient.MockDoer {
				t.Helper()

				doer := mockhttpclient.NewMockDoer(t)
				doer.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
					return responseWithBody(req, http.StatusOK, io.NopCloser(iotest.ErrReader(context.Canceled))), nil
				}).Once()

				return doer
			},
			expectedResult:    appport.ChargeResult{},
			expectedError:     context.Canceled,
			expectedDoCalls:   1,
			expectedWaitCalls: 1,
		},
		{
			name: "oversized 200 body is a terminal invalid response",
			doer: func(t *testing.T) *mockhttpclient.MockDoer {
				t.Helper()

				body := strings.Repeat("x", 8192)
				doer := mockhttpclient.NewMockDoer(t)
				doer.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
					return responseWithBody(req, http.StatusOK, io.NopCloser(strings.NewReader(body))), nil
				}).Once()

				return doer
			},
			expectedResult:    appport.ChargeResult{},
			expectedError:     entity.NewError(CodeInvalidResponse, msgResponseRead),
			expectedDoCalls:   1,
			expectedWaitCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := tc.doer(t)
			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			policy := params.Methods[valueobject.MethodCard]
			policy.Retry = testRetryPolicy(3)
			params.Methods[valueobject.MethodCard] = policy

			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).
				Return(nil).Times(tc.expectedWaitCalls)

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.Charge(context.Background(), baseCharge())
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			doer.AssertNumberOfCalls(t, "Do", tc.expectedDoCalls)
		})
	}
}

func TestSandboxResolution(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name              string
		operation         string
		call              func(*Processor) (appport.ChargeResult, error)
		expectedResult    appport.ChargeResult
		expectedError     error
		expectedWaitCalls int
	}

	testCases := []testCase{
		{
			name:      "status resolves a scripted timeout to captured",
			operation: operationStatus,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.GetStatus(context.Background(), valueobject.TenantID("tenant-1"), "idem-timeout", time.Second)
			},
			expectedResult: appport.ChargeResult{
				ProviderID: "sandbox_idem_timeout",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "sandbox_idem_timeout",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name:      "failed challenge resolves to decline",
			operation: operationChallenge,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					TenantID:   valueobject.TenantID("tenant-1"),
					ProviderID: "pm_failed_challenge",
					Succeeded:  false,
					Timeout:    time.Second,
				})
			},
			expectedResult: appport.ChargeResult{
				ProviderID:  "sandbox_pm_failed_challenge",
				Status:      string(valueobject.PaymentFailed),
				TraceID:     "sandbox_pm_failed_challenge",
				DeclineCode: "card_declined",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
		{
			name:      "succeeded challenge resolves to captured",
			operation: operationChallenge,
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					TenantID:   valueobject.TenantID("tenant-1"),
					ProviderID: "pm_ok_challenge",
					Succeeded:  true,
					Timeout:    time.Second,
				})
			},
			expectedResult: appport.ChargeResult{
				ProviderID: "sandbox_pm_ok_challenge",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "sandbox_pm_ok_challenge",
			},
			expectedError:     nil,
			expectedWaitCalls: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, egressWaiter, breaker := testParams(t, ModeSandbox, nil)
			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, tc.operation).
				Return(nil).Times(tc.expectedWaitCalls)

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := tc.call(processor)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			egressWaiter.AssertNumberOfCalls(t, "Wait", tc.expectedWaitCalls)
		})
	}
}

func TestRetryKeyReuse(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name             string
		operation        string
		responses        []httpStatusBody
		call             func(*Processor) (appport.ChargeResult, error)
		expectedKey      string
		expectedResult   appport.ChargeResult
		expectedError    error
		expectedAttempts int
	}

	testCases := []testCase{
		{
			name:      "charge reuses one key across attempts",
			operation: operationCharge,
			responses: []httpStatusBody{
				{statusCode: 500, body: ""},
				{statusCode: 200, body: `{"id":"pm_retry","status":"captured"}`},
			},
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.Charge(context.Background(), baseCharge())
			},
			expectedKey: "idem-1",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_retry",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_retry",
			},
			expectedError:    nil,
			expectedAttempts: 2,
		},
		{
			name:      "refund reuses one key across attempts",
			operation: operationRefund,
			responses: []httpStatusBody{
				{statusCode: 500, body: ""},
				{statusCode: 200, body: `{"id":"pm_refund_retry","status":"succeeded"}`},
			},
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.RefundCharge(context.Background(), appport.RefundChargeRequest{
					TenantID:       valueobject.TenantID("tenant-1"),
					ProviderID:     "pm_refund_retry",
					AmountMinor:    100,
					IdempotencyKey: "refund-retry-1",
					Timeout:        time.Second,
				})
			},
			expectedKey: "refund-retry-1",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_refund_retry",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_refund_retry",
			},
			expectedError:    nil,
			expectedAttempts: 2,
		},
		{
			name:      "429 then success reacquires a permit",
			operation: operationCharge,
			responses: []httpStatusBody{
				{statusCode: http.StatusTooManyRequests, body: ""},
				{statusCode: 200, body: `{"id":"pm_429","status":"captured"}`},
			},
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.Charge(context.Background(), baseCharge())
			},
			expectedKey: "idem-1",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_429",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_429",
			},
			expectedError:    nil,
			expectedAttempts: 2,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := mockhttpclient.NewMockDoer(t)

			var keys []string

			for _, response := range tc.responses {
				doer.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
					keys = append(keys, req.Header.Get("Idempotency-Key"))

					return httpResponse(req, response.statusCode, response.body), nil
				}).Once()
			}

			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			policy := params.DefaultPolicy
			policy.Retry = testRetryPolicy(3)
			params.DefaultPolicy = policy
			cardPolicy := params.Methods[valueobject.MethodCard]
			cardPolicy.Retry = testRetryPolicy(3)
			params.Methods[valueobject.MethodCard] = cardPolicy

			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, tc.operation).
				Return(nil).Times(tc.expectedAttempts)

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := tc.call(processor)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			assert.Len(t, keys, tc.expectedAttempts)

			for _, key := range keys {
				assert.Equal(t, tc.expectedKey, key)
			}
		})
	}
}

func TestValidateStatusAndChallengeInputs(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name          string
		call          func(*Processor) (appport.ChargeResult, error)
		expectedError error
	}

	testCases := []testCase{
		{
			name: "get status with empty tenant",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.GetStatus(context.Background(), valueobject.TenantID(""), "idem-1", time.Second)
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "get status with empty key",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.GetStatus(context.Background(), valueobject.TenantID("tenant-1"), "", time.Second)
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "challenge completion with empty tenant",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					ProviderID: "pm_challenge",
				})
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
		{
			name: "challenge completion with empty provider id",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					TenantID: valueobject.TenantID("tenant-1"),
				})
			},
			expectedError: entity.NewError(CodeInvalidRequest, msgInvalidRequest),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := mockhttpclient.NewMockDoer(t)
			params, _, _ := testParams(t, ModeLive, doer)
			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := tc.call(processor)
			assert.Equal(t, appport.ChargeResult{}, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestBreakerHalfOpenProbe(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "half-open breaker admits one probe",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_probe",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_probe",
			},
			expectedError: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doer := scriptDoer(t, []httpStatusBody{
				{statusCode: 200, body: `{"id":"pm_probe","status":"captured"}`},
			})
			params, egressWaiter, breaker := testParams(t, ModeLive, doer)
			breaker.EXPECT().State().Return(kernelres.StateHalfOpen).Once()
			breaker.EXPECT().Execute(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(ctx context.Context, _, _ string, fn func(context.Context) error) error {
					return fn(ctx)
				}).Once()
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, operationCharge).Return(nil).Once()

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.Charge(context.Background(), baseCharge())
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
			breaker.AssertNumberOfCalls(t, "Execute", 1)
		})
	}
}

func TestHTTPLiveProvider(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		call           func(*Processor) (appport.ChargeResult, error)
		response       string
		wantPath       string
		wantKey        string
		wantQueryKey   string
		expectedResult appport.ChargeResult
		expectedError  error
	}

	testCases := []testCase{
		{
			name: "charge over http",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.Charge(context.Background(), baseCharge())
			},
			response: `{"id":"pm_charge","status":"captured"}`,
			wantPath: "/v1/payment_intents",
			wantKey:  "idem-1",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_charge",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_charge",
			},
			expectedError: nil,
		},
		{
			name: "refund over http",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.RefundCharge(context.Background(), appport.RefundChargeRequest{
					TenantID:       valueobject.TenantID("tenant-1"),
					ProviderID:     "pm_refund",
					AmountMinor:    100,
					IdempotencyKey: "refund-1",
					Timeout:        time.Second,
				})
			},
			response: `{"id":"pm_refund","status":"succeeded"}`,
			wantPath: "/v1/refunds",
			wantKey:  "refund-1",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_refund",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_refund",
			},
			expectedError: nil,
		},
		{
			name: "status over http",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.GetStatus(context.Background(), valueobject.TenantID("tenant-1"), "idem-timeout", time.Second)
			},
			response:     `{"id":"pm_status","status":"captured"}`,
			wantPath:     "/v1/payment_intents/status",
			wantKey:      "idem-timeout",
			wantQueryKey: "idem-timeout",
			expectedResult: appport.ChargeResult{
				ProviderID: "pm_status",
				Status:     string(valueobject.PaymentCaptured),
				TraceID:    "pm_status",
			},
			expectedError: nil,
		},
		{
			name: "challenge completion over http",
			call: func(p *Processor) (appport.ChargeResult, error) {
				return p.CompleteChallenge(context.Background(), appport.ChallengeCompletion{
					TenantID:   valueobject.TenantID("tenant-1"),
					ProviderID: "pm_challenge",
					Succeeded:  true,
					Timeout:    time.Second,
				})
			},
			response: `{"id":"pm_challenge","status":"captured"}`,
			wantPath: "/v1/payment_intents/challenge",
			wantKey:  "pm_challenge",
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

			var (
				mu          sync.Mutex
				gotPath     string
				gotKey      string
				gotQueryKey string
				gotAuth     string
			)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				gotPath = r.URL.Path
				gotKey = r.Header.Get("Idempotency-Key")
				gotQueryKey = r.URL.Query().Get("idempotency_key")
				gotAuth = r.Header.Get("Authorization")
				mu.Unlock()

				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			}))
			t.Cleanup(server.Close)

			client, err := httpclient.NewShared(httpclient.Params{
				Timeout:             time.Second,
				MaxIdleConns:        1,
				MaxIdleConnsPerHost: 1,
			})
			require.NoError(t, err)

			params, egressWaiter, breaker := testParams(t, ModeLive, client)
			params.BaseURL = server.URL

			allowBreaker(breaker)
			egressWaiter.EXPECT().Wait(mock.Anything, egressProvider, mock.Anything).Return(nil).Once()

			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := tc.call(processor)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)

			mu.Lock()
			defer mu.Unlock()

			assert.Equal(t, tc.wantPath, gotPath)
			assert.Equal(t, tc.wantKey, gotKey)
			assert.Equal(t, tc.wantQueryKey, gotQueryKey)
			assert.Equal(t, "Bearer test-key", gotAuth)
		})
	}
}

func TestWebhookRejections(t *testing.T) {
	t.Parallel()

	body := []byte(`{"type":"payment_intent.succeeded","tenant_id":"tenant-1","data":{"id":"pi_1","status":"captured"}}`)
	now := time.Now().UTC()

	type testCase struct {
		name            string
		body            []byte
		timestampHeader string
		signatureHeader string
		expectedResult  ProcessorEvent
		expectedError   error
	}

	testCases := []testCase{
		{
			name:            "missing signature header",
			body:            body,
			timestampHeader: webhook.TimestampHeader(now),
			signatureHeader: "",
			expectedResult:  ProcessorEvent{},
			expectedError:   entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:            "malformed signature values",
			body:            body,
			timestampHeader: webhook.TimestampHeader(now),
			signatureHeader: "v1=not-hex",
			expectedResult:  ProcessorEvent{},
			expectedError:   entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:            "non-positive timestamp",
			body:            body,
			timestampHeader: "0",
			signatureHeader: "v1=deadbeef",
			expectedResult:  ProcessorEvent{},
			expectedError:   entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:            "empty body",
			body:            nil,
			timestampHeader: webhook.TimestampHeader(now),
			signatureHeader: "v1=deadbeef",
			expectedResult:  ProcessorEvent{},
			expectedError:   entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, _, _ := testParams(t, ModeSandbox, nil)
			processor, err := NewProcessor(params)
			require.NoError(t, err)

			actualResult, err := processor.VerifyAndParse(context.Background(), tc.body, tc.timestampHeader, tc.signatureHeader)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}
