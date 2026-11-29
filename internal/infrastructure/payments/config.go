// Package payments adapts a payment processor behind the application
// PaymentProcessor port (E10-T03). It owns request validation, classified
// retries with one egress permit per attempt, per-method breakers, SCA/3DS
// outcome mapping, and verified inbound webhooks. No provider SDK type and no
// cardholder data crosses the port; the credential is never logged or stored.
package payments

import (
	"maps"
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/egress"
	"github.com/kadekutama/go-template/internal/infrastructure/httpclient"
	infraresilience "github.com/kadekutama/go-template/internal/infrastructure/resilience"
	"github.com/kadekutama/go-template/internal/infrastructure/webhook"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	"github.com/kadekutama/go-template/internal/shared/kernel/sleep"
	"github.com/kadekutama/go-template/internal/shared/kernel/validate"
)

// Adapter-local typed error codes. Stable UPPER_SNAKE tokens are mapped by
// application/interface layers onto the AppError envelope.
const (
	// CodeInvalidConfig reports missing or contradictory constructor params.
	CodeInvalidConfig = "PAYMENT_INVALID_CONFIG"
	// CodeInvalidRequest reports an invalid port-method input.
	CodeInvalidRequest = "PAYMENT_INVALID_REQUEST"
	// CodeInvalidResponse reports an unusable provider payload.
	CodeInvalidResponse = "PAYMENT_INVALID_RESPONSE"
	// CodeProviderUnavailable reports transport/5xx/429/breaker failures.
	CodeProviderUnavailable = "PAYMENT_PROVIDER_UNAVAILABLE"
	// CodeProviderRejected reports a permanent provider rejection.
	CodeProviderRejected = "PAYMENT_PROVIDER_REJECTED"
	// CodeEgressUnavailable reports an egress denial or store failure.
	CodeEgressUnavailable = "PAYMENT_EGRESS_UNAVAILABLE"
	// CodeOutcomeUnknown reports a timeout before a final provider answer.
	CodeOutcomeUnknown = "PAYMENT_OUTCOME_UNKNOWN"
	// CodeWebhookInvalid reports a rejected inbound webhook.
	CodeWebhookInvalid = "PAYMENT_WEBHOOK_INVALID"
	// CodeSettlementUnsupported reports a rail without a documented window.
	CodeSettlementUnsupported = "PAYMENT_SETTLEMENT_METHOD_UNSUPPORTED"
)

// Mode values are protocol/deployment selectors, not runtime knobs hidden in
// Go code: payments.mode carries them from configuration.
const (
	ModeSandbox = "sandbox"
	ModeLive    = "live"
)

// Provider-operation policy names. They are colon-safe egress key components
// and are mirrored in config/egress/payment-processor.yaml.
const (
	operationCharge    = "charge"
	operationRefund    = "refund"
	operationStatus    = "status"
	operationChallenge = "challenge"
	egressProvider     = "payment-processor"
)

// Safe redaction tokens. Provider text, URLs, credentials, and PAN-shaped
// values are never echoed into an error or a log line.
const (
	msgRequestFailed    = "payments: provider request failed"
	msgResponseRead     = "payments: provider response could not be read"
	msgProviderDown     = "payments: provider is unavailable"
	msgProviderRejected = "payments: provider rejected the request"
	msgBreakerOpen      = "payments: provider breaker is open"
	msgFetchTimedOut    = "payments: provider did not answer before the deadline"
	msgEgressFailed     = "payments: provider egress admission failed"
	msgUnknownOutcome   = "payments: provider outcome is unknown; resolve with GetStatus"
)

// MethodPolicy bundles the per-rail timeout, bounded retry policy, and
// breaker. A card outage therefore cannot open the ACH breaker.
type MethodPolicy struct {
	Timeout time.Duration
	Retry   kernelres.RetryPolicy
	Breaker kernelres.Breaker
}

// Params wires a Processor (Parameter Object pattern). Data fields carry
// validation tags; dependency seams are checked explicitly so callers get a
// typed PAYMENT_INVALID_CONFIG error instead of (nil, nil).
type Params struct {
	Mode             string                                         `validate:"required,oneof=sandbox live"`
	BaseURL          string                                         `validate:"required,url"`
	APIKey           string                                         `validate:"-"`
	Source           string                                         `validate:"required,min=1,max=64"`
	ChargePath       string                                         `validate:"required,startswith=/"`
	RefundPath       string                                         `validate:"required,startswith=/"`
	StatusPath       string                                         `validate:"required,startswith=/"`
	ChallengePath    string                                         `validate:"required,startswith=/"`
	WebhookPath      string                                         `validate:"required,startswith=/"`
	MaxResponseBytes int64                                          `validate:"required,min=1"`
	WebhookSecrets   []string                                       `validate:"min=1"`
	WebhookTolerance time.Duration                                  `validate:"required,gt=0"`
	SandboxLatency   time.Duration                                  `validate:"gte=0"`
	HTTPClient       httpclient.Doer                                `validate:"-"`
	Egress           egress.Waiter                                  `validate:"-"`
	Clock            appport.Clock                                  `validate:"-"`
	Sleeper          sleep.Sleeper                                  `validate:"-"`
	RetrySleep       infraresilience.SleepFunc                      `validate:"-"`
	Methods          map[valueobject.PaymentMethod]MethodPolicy     `validate:"-"`
	Settlements      map[valueobject.PaymentMethod]SettlementWindow `validate:"-"`
	DefaultPolicy    MethodPolicy                                   `validate:"-"`
}

// Validate checks construction params deterministically.
func (p Params) Validate() error {
	if err := validate.Struct("payments", "params", p); err != nil {
		return configError("payments: params are invalid: " + err.Error())
	}

	if p.Egress == nil {
		return configError("payments: egress limiter is required")
	}

	if p.Clock == nil {
		return configError("payments: clock is required")
	}

	if strings.EqualFold(p.Mode, ModeLive) {
		if p.HTTPClient == nil {
			return configError("payments: http client is required in live mode")
		}

		if strings.TrimSpace(p.APIKey) == "" {
			return configError("payments: provider api key is required in live mode")
		}
	}

	if err := validatePolicy("payments: default policy", p.DefaultPolicy); err != nil {
		return err
	}

	for _, method := range []valueobject.PaymentMethod{
		valueobject.MethodACH,
		valueobject.MethodWire,
		valueobject.MethodRTP,
		valueobject.MethodCard,
		valueobject.MethodCrypto,
		valueobject.MethodWallet,
	} {
		policy, ok := p.Methods[method]
		if !ok {
			return configError("payments: missing policy for method " + string(method))
		}

		if err := validatePolicy("payments: policy for "+string(method), policy); err != nil {
			return err
		}

		window, ok := p.Settlements[method]
		if !ok {
			return configError("payments: missing settlement window for method " + string(method))
		}

		if window.Min > window.Max {
			return configError("payments: settlement window for method " + string(method) + " is inverted")
		}
	}

	return nil
}

func validatePolicy(label string, policy MethodPolicy) error {
	if policy.Timeout <= 0 {
		return configError(label + " requires a positive timeout")
	}

	if policy.Breaker == nil {
		return configError(label + " requires a breaker")
	}

	if err := policy.Retry.Validate(); err != nil {
		return configError(label + " has an invalid retry policy")
	}

	return nil
}

// Processor implements appport.PaymentProcessor with an internal provider
// seam that is either the credential-free sandbox or the live HTTP adapter.
type Processor struct {
	source           string
	chargePath       string
	refundPath       string
	statusPath       string
	challengePath    string
	webhookPath      string
	maxResponseBytes int64
	sandboxLatency   time.Duration
	provider         provider
	egress           egress.Waiter
	sleeper          sleep.Sleeper
	retrySleep       infraresilience.SleepFunc
	methods          map[valueobject.PaymentMethod]MethodPolicy
	settlements      map[valueobject.PaymentMethod]SettlementWindow
	defaultPolicy    MethodPolicy
	signer           *webhook.Signer
}

// NewProcessor validates params and builds an immutable adapter. It never
// returns (nil, nil).
func NewProcessor(params Params) (*Processor, error) {
	if err := params.Validate(); err != nil {
		return nil, err
	}

	signer, err := webhook.NewSigner(webhook.SignerParams{
		Secrets:   params.WebhookSecrets,
		Tolerance: params.WebhookTolerance,
	})
	if err != nil {
		return nil, configError("payments: webhook signer is invalid")
	}

	var impl provider
	if strings.EqualFold(params.Mode, ModeLive) {
		impl, err = newLiveProvider(params)
		if err != nil {
			return nil, err
		}
	} else {
		impl = newSandboxProvider(params)
	}

	sleeper := params.Sleeper
	if sleeper == nil {
		sleeper = sleep.TimerSleeper{}
	}

	retrySleep := params.RetrySleep
	if retrySleep == nil {
		retrySleep = infraresilience.RealSleep
	}

	return &Processor{
		source:           params.Source,
		chargePath:       params.ChargePath,
		refundPath:       params.RefundPath,
		statusPath:       params.StatusPath,
		challengePath:    params.ChallengePath,
		webhookPath:      params.WebhookPath,
		maxResponseBytes: params.MaxResponseBytes,
		sandboxLatency:   params.SandboxLatency,
		provider:         impl,
		egress:           params.Egress,
		sleeper:          sleeper,
		retrySleep:       retrySleep,
		methods:          maps.Clone(params.Methods),
		settlements:      maps.Clone(params.Settlements),
		defaultPolicy:    params.DefaultPolicy,
		signer:           signer,
	}, nil
}

func configError(message string) error {
	return entity.NewError(CodeInvalidConfig, message)
}
