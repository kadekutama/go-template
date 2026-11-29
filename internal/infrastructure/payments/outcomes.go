package payments

import (
	"regexp"
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/pkg/jsonparser"
)

// Provider status tokens are protocol facts translated at this boundary;
// provider text never crosses the port.
const (
	statusRequiresAction = "requires_action"
	statusAuthorized     = "authorized"
	statusCaptured       = "captured"
	statusSucceeded      = "succeeded"
	statusPending        = "pending"
	statusFailed         = "failed"
	statusDeclined       = "declined"
)

// providerOutcome is the normalized provider answer.
type providerOutcome struct {
	providerID     string
	status         string
	declineCode    string
	returnURL      string
	clientToken    string
	exemption      string
	requiresAction bool
}

type providerAction struct {
	Type        string `json:"type"`
	ReturnURL   string `json:"return_url"`
	ClientToken string `json:"client_token"`
}

type providerPayload struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	Source         string          `json:"source"`
	RequiresAction bool            `json:"requires_action"`
	ReturnURL      string          `json:"return_url"`
	ClientToken    string          `json:"client_token"`
	DeclineCode    string          `json:"decline_code"`
	Exemption      string          `json:"exemption"`
	NextAction     *providerAction `json:"next_action"`
}

// parseOutcome decodes one size-capped provider body into a normalized
// outcome. No amount passes through float64 and no raw body is attached to an
// error.
func parseOutcome(body []byte, maxResponseBytes int64) (providerOutcome, error) {
	if int64(len(body)) > maxResponseBytes {
		return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	var payload providerPayload
	if err := jsonparser.Unmarshal(body, &payload); err != nil {
		return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	payload.ID = strings.TrimSpace(payload.ID)
	if payload.ID == "" {
		return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	outcome := providerOutcome{
		providerID:     payload.ID,
		exemption:      strings.TrimSpace(payload.Exemption),
		requiresAction: payload.RequiresAction,
	}

	if payload.NextAction != nil {
		if payload.NextAction.ReturnURL != "" {
			outcome.returnURL = payload.NextAction.ReturnURL
		}

		if payload.NextAction.ClientToken != "" {
			outcome.clientToken = payload.NextAction.ClientToken
		}
	}

	if outcome.returnURL == "" {
		outcome.returnURL = payload.ReturnURL
	}

	if outcome.clientToken == "" {
		outcome.clientToken = payload.ClientToken
	}

	switch strings.ToLower(strings.TrimSpace(payload.Status)) {
	case statusRequiresAction:
		outcome.requiresAction = true

		outcome.status = string(valueobject.PaymentRequiresAction)
		if outcome.returnURL == "" || outcome.clientToken == "" {
			return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
		}
	case statusAuthorized:
		outcome.status = string(valueobject.PaymentAuthorized)
	case statusCaptured, statusSucceeded:
		outcome.status = string(valueobject.PaymentCaptured)
	case statusPending:
		outcome.status = string(valueobject.PaymentPendingSettle)
	case statusFailed, statusDeclined:
		outcome.status = string(valueobject.PaymentFailed)

		outcome.declineCode = strings.TrimSpace(payload.DeclineCode)
		if outcome.declineCode == "" {
			return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
		}
	default:
		return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	// A provider must not mix a final status with a challenge flag: silently
	// coercing it would either lose the decline or emit a challenge without the
	// URL/token needed to complete 3DS.
	if outcome.requiresAction && outcome.status != string(valueobject.PaymentRequiresAction) {
		return providerOutcome{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	return outcome, nil
}

// toChargeResult maps the normalized outcome onto the application port. It
// returns a typed error for an internal status that cannot cross the port.
func toChargeResult(outcome providerOutcome) (appport.ChargeResult, error) {
	if _, err := valueobject.ParsePaymentStatus(outcome.status); err != nil {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidResponse, msgResponseRead)
	}

	return appport.ChargeResult{
		ProviderID:     outcome.providerID,
		Status:         outcome.status,
		RequiresAction: outcome.requiresAction,
		TraceID:        outcome.providerID,
		ReturnURL:      outcome.returnURL,
		ClientToken:    outcome.clientToken,
		DeclineCode:    outcome.declineCode,
		Exemption:      outcome.exemption,
	}, nil
}

// panShape matches a primary account number candidate: 13–19 digits with at
// most one space or dash between digits. It is a deliberately conservative
// shape check, not Luhn verification: a numeric token with this shape is
// rejected before any provider call or log line.
var panShape = regexp.MustCompile(`^(?:[0-9][ -]?){12,18}[0-9]$`)

// looksLikePAN reports whether ref has a PAN shape. Tokenized instrument
// references carry alphabetic prefixes and never match this expression.
func looksLikePAN(ref string) bool {
	return panShape.MatchString(strings.TrimSpace(ref))
}

// SettlementWindow is the operator-configurable per-rail settlement
// expectation. Business days are described, not converted into a promise.
type SettlementWindow struct {
	Min time.Duration
	Max time.Duration
}

const msgSettlementUnsupported = "payments: method has no configured settlement window"
