package payments

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/webhook"
)

func signedWebhook(t *testing.T, secret string, body []byte, at time.Time) (string, string) {
	t.Helper()

	signer, err := webhook.NewSigner(webhook.SignerParams{Secrets: []string{secret}, Tolerance: time.Minute})
	require.NoError(t, err)

	return webhook.TimestampHeader(at), signer.Sign(body, at)
}

func TestVerifyAndParse(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	validBody := []byte(`{"type":"payment_intent.succeeded","tenant_id":"tenant-1","data":{"id":"pi_1","provider_id":"pm_1","status":"captured"}}`)

	type testCase struct {
		name             string
		secrets          []string
		body             []byte
		signSecret       string
		timestamp        time.Time
		corruptSignature bool
		expectedResult   ProcessorEvent
		expectedError    error
	}

	testCases := []testCase{
		{
			name:       "valid signature maps to succeeded event",
			secrets:    []string{"webhook-secret"},
			body:       validBody,
			signSecret: "webhook-secret",
			timestamp:  now,
			expectedResult: ProcessorEvent{
				Type:       eventSucceeded,
				PaymentID:  "pi_1",
				ProviderID: "pm_1",
				TenantID:   valueobject.TenantID("tenant-1"),
				Status:     string(valueobject.PaymentCaptured),
				Endpoint:   "/v1/webhooks/processor",
			},
			expectedError: nil,
		},
		{
			name:       "rotated secret is accepted during overlap",
			secrets:    []string{"primary-secret", "secondary-secret"},
			body:       validBody,
			signSecret: "secondary-secret",
			timestamp:  now,
			expectedResult: ProcessorEvent{
				Type:       eventSucceeded,
				PaymentID:  "pi_1",
				ProviderID: "pm_1",
				TenantID:   valueobject.TenantID("tenant-1"),
				Status:     string(valueobject.PaymentCaptured),
				Endpoint:   "/v1/webhooks/processor",
			},
			expectedError: nil,
		},
		{
			name:             "wrong signature is rejected",
			secrets:          []string{"webhook-secret"},
			body:             validBody,
			signSecret:       "other-secret",
			timestamp:        now,
			corruptSignature: true,
			expectedResult:   ProcessorEvent{},
			expectedError:    entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:           "timestamp outside tolerance is rejected",
			secrets:        []string{"webhook-secret"},
			body:           validBody,
			signSecret:     "webhook-secret",
			timestamp:      now.Add(-time.Hour),
			expectedResult: ProcessorEvent{},
			expectedError:  entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:           "unknown event type is rejected",
			secrets:        []string{"webhook-secret"},
			body:           []byte(`{"type":"invoice.paid","tenant_id":"tenant-1","data":{"id":"pi_1","status":"captured"}}`),
			signSecret:     "webhook-secret",
			timestamp:      now,
			expectedResult: ProcessorEvent{},
			expectedError:  entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
		{
			name:           "missing tenant is rejected",
			secrets:        []string{"webhook-secret"},
			body:           []byte(`{"type":"payment_intent.succeeded","data":{"id":"pi_1","status":"captured"}}`),
			signSecret:     "webhook-secret",
			timestamp:      now,
			expectedResult: ProcessorEvent{},
			expectedError:  entity.NewError(CodeWebhookInvalid, msgWebhookInvalid),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params, _, _ := testParams(t, ModeSandbox, nil)
			params.WebhookSecrets = tc.secrets
			processor, err := NewProcessor(params)
			require.NoError(t, err)

			timestampHeader, signature := signedWebhook(t, tc.signSecret, tc.body, tc.timestamp)
			if tc.corruptSignature {
				signature = "v1=deadbeef"
			}

			actualResult, err := processor.VerifyAndParse(context.Background(), tc.body, timestampHeader, signature)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedError, err)
		})
	}
}

func TestMapProcessorEventType(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		eventType      string
		expectedResult string
		expectedOK     bool
	}

	testCases := []testCase{
		{
			name:           "succeeded",
			eventType:      "payment_intent.succeeded",
			expectedResult: eventSucceeded,
			expectedOK:     true,
		},
		{
			name:           "requires action",
			eventType:      "payment_intent.requires_action",
			expectedResult: eventRequiresAction,
			expectedOK:     true,
		},
		{
			name:           "canceled",
			eventType:      "payment_intent.canceled",
			expectedResult: eventCanceled,
			expectedOK:     true,
		},
		{
			name:           "empty type rejected",
			eventType:      "",
			expectedResult: "",
			expectedOK:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, ok := mapProcessorEventType(tc.eventType)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedOK, ok)
		})
	}
}

func TestMapEventStatus(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name           string
		raw            string
		expectedResult string
		expectedOK     bool
	}

	testCases := []testCase{
		{
			name:           "requires action",
			raw:            "requires_action",
			expectedResult: string(valueobject.PaymentRequiresAction),
			expectedOK:     true,
		},
		{
			name:           "declined",
			raw:            "DECLINED",
			expectedResult: string(valueobject.PaymentFailed),
			expectedOK:     true,
		},
		{
			name:           "unknown status rejected",
			raw:            "posted",
			expectedResult: "",
			expectedOK:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			actualResult, ok := mapEventStatus(tc.raw)
			assert.Equal(t, tc.expectedResult, actualResult)
			assert.Equal(t, tc.expectedOK, ok)
		})
	}
}
