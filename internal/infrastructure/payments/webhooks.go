package payments

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/pkg/jsonparser"
)

// Internal event names from internal/domain/event/payment.go. Provider event
// names are mapped through an allowlist; provider text is never dispatched.
const (
	eventSucceeded      = "payment_intent.succeeded.v1"
	eventFailed         = "payment_intent.failed.v1"
	eventRequiresAction = "payment_intent.requires_action.v1"
	eventCanceled       = "payment_intent.canceled.v1"
)

// ProcessorEvent is the verified external fact handed to E06/E11 handling.
// It is not a ledger command and never posts an entry.
type ProcessorEvent struct {
	Type       string
	PaymentID  string
	ProviderID string
	TenantID   valueobject.TenantID
	Status     string
	Endpoint   string
}

type processorWebhookPayload struct {
	Type     string `json:"type"`
	TenantID string `json:"tenant_id"`
	Data     struct {
		ID         string `json:"id"`
		ProviderID string `json:"provider_id"`
		Status     string `json:"status"`
	} `json:"data"`
}

// VerifyAndParse verifies the provider signature over timestamp + "." + raw
// body using the shared webhook signer (rotation, constant-time comparison,
// replay tolerance) and maps an accepted payload to a payment_intent.* event.
func (p *Processor) VerifyAndParse(
	ctx context.Context,
	rawBody []byte,
	timestampHeader string,
	signatureHeader string,
) (ProcessorEvent, error) {
	if err := ctx.Err(); err != nil {
		return ProcessorEvent{}, err
	}

	if len(rawBody) == 0 || int64(len(rawBody)) > p.maxResponseBytes {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	seconds, err := strconv.ParseInt(strings.TrimSpace(timestampHeader), 10, 64)
	if err != nil || seconds <= 0 {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	if err := p.signer.Verify(rawBody, time.Unix(seconds, 0).UTC(), signatureHeader); err != nil {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	var payload processorWebhookPayload
	if err := jsonparser.Unmarshal(rawBody, &payload); err != nil {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	eventType, ok := mapProcessorEventType(strings.TrimSpace(payload.Type))
	if !ok {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	payload.TenantID = strings.TrimSpace(payload.TenantID)

	payload.Data.ID = strings.TrimSpace(payload.Data.ID)
	if payload.TenantID == "" || payload.Data.ID == "" {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	status, ok := mapEventStatus(payload.Data.Status)
	if !ok {
		return ProcessorEvent{}, entity.NewError(CodeWebhookInvalid, msgWebhookInvalid)
	}

	return ProcessorEvent{
		Type:       eventType,
		PaymentID:  payload.Data.ID,
		ProviderID: strings.TrimSpace(payload.Data.ProviderID),
		TenantID:   valueobject.TenantID(payload.TenantID),
		Status:     status,
		Endpoint:   p.webhookPath,
	}, nil
}

func mapProcessorEventType(eventType string) (string, bool) {
	switch eventType {
	case "payment_intent.succeeded":
		return eventSucceeded, true
	case "payment_intent.failed":
		return eventFailed, true
	case "payment_intent.requires_action":
		return eventRequiresAction, true
	case "payment_intent.canceled":
		return eventCanceled, true
	default:
		return "", false
	}
}

func mapEventStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case statusRequiresAction:
		return string(valueobject.PaymentRequiresAction), true
	case statusAuthorized:
		return string(valueobject.PaymentAuthorized), true
	case statusCaptured, statusSucceeded:
		return string(valueobject.PaymentCaptured), true
	case statusPending:
		return string(valueobject.PaymentPendingSettle), true
	case statusFailed, statusDeclined:
		return string(valueobject.PaymentFailed), true
	default:
		return "", false
	}
}

const msgWebhookInvalid = "payments: processor webhook was rejected"
