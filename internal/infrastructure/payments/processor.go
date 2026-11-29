package payments

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	appport "github.com/kadekutama/go-template/internal/application/port"
	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	infraresilience "github.com/kadekutama/go-template/internal/infrastructure/resilience"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	"github.com/kadekutama/go-template/pkg/jsonparser"
)

// Charge moves money once per idempotency key. Timeouts are the tightest of
// the caller deadline, request Timeout, and the per-method configured timeout;
// a timeout becomes PAYMENT_OUTCOME_UNKNOWN and is never blind-retried.
func (p *Processor) Charge(ctx context.Context, req appport.ChargeRequest) (appport.ChargeResult, error) {
	if err := validateCharge(req); err != nil {
		return appport.ChargeResult{}, err
	}

	policy, err := p.policyFor(req.Method)
	if err != nil {
		return appport.ChargeResult{}, err
	}

	policy.Timeout = effectiveTimeout(req.Timeout, policy.Timeout)

	body, err := jsonparser.Marshal(chargeBody{
		IntentID:      req.IntentID,
		AmountMinor:   req.AmountMinor,
		AssetCode:     string(req.AssetCode),
		Method:        string(req.Method),
		InstrumentRef: req.InstrumentRef,
	})
	if err != nil {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidRequest, msgRequestFailed)
	}

	outcome, err := p.callOutcome(ctx, operationCharge, policy, req.IdempotencyKey, providerRequest{
		operation:      operationCharge,
		httpMethod:     http.MethodPost,
		path:           p.chargePath,
		body:           body,
		idempotencyKey: req.IdempotencyKey,
		method:         req.Method,
	})
	if err != nil {
		return appport.ChargeResult{}, err
	}

	return toChargeResult(outcome)
}

// RefundCharge reverses a charge under explicit policy. It reuses the caller's
// idempotency key on every attempt and never mints a new one.
func (p *Processor) RefundCharge(ctx context.Context, req appport.RefundChargeRequest) (appport.ChargeResult, error) {
	if err := validateRefund(req); err != nil {
		return appport.ChargeResult{}, err
	}

	policy := p.defaultPolicy
	policy.Timeout = effectiveTimeout(req.Timeout, policy.Timeout)

	body, err := jsonparser.Marshal(refundBody{
		ProviderID:  req.ProviderID,
		AmountMinor: req.AmountMinor,
	})
	if err != nil {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidRequest, msgRequestFailed)
	}

	outcome, err := p.callOutcome(ctx, operationRefund, policy, req.IdempotencyKey, providerRequest{
		operation:      operationRefund,
		httpMethod:     http.MethodPost,
		path:           p.refundPath,
		body:           body,
		idempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return appport.ChargeResult{}, err
	}

	return toChargeResult(outcome)
}

// GetStatus resolves an unknown provider outcome with a strong read keyed by
// the original idempotency key. It is safe to poll with backoff.
func (p *Processor) GetStatus(
	ctx context.Context,
	tenant valueobject.TenantID,
	idempotencyKey string,
	timeout time.Duration,
) (appport.ChargeResult, error) {
	if strings.TrimSpace(string(tenant)) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	policy := p.defaultPolicy
	policy.Timeout = effectiveTimeout(timeout, policy.Timeout)

	outcome, err := p.callOutcome(ctx, operationStatus, policy, idempotencyKey, providerRequest{
		operation:      operationStatus,
		httpMethod:     http.MethodGet,
		path:           p.statusPath,
		idempotencyKey: idempotencyKey,
	})
	if err != nil {
		return appport.ChargeResult{}, err
	}

	return toChargeResult(outcome)
}

// CompleteChallenge finishes an SCA/3DS challenge. Both attempts of an
// idempotent provider call carry the same provider ID.
func (p *Processor) CompleteChallenge(ctx context.Context, completion appport.ChallengeCompletion) (appport.ChargeResult, error) {
	if strings.TrimSpace(string(completion.TenantID)) == "" || strings.TrimSpace(completion.ProviderID) == "" {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	policy := p.defaultPolicy
	policy.Timeout = effectiveTimeout(completion.Timeout, policy.Timeout)

	body, err := jsonparser.Marshal(challengeBody{
		ProviderID: completion.ProviderID,
		Succeeded:  completion.Succeeded,
	})
	if err != nil {
		return appport.ChargeResult{}, entity.NewError(CodeInvalidRequest, msgRequestFailed)
	}

	outcome, err := p.callOutcome(ctx, operationChallenge, policy, completion.ProviderID, providerRequest{
		operation:      operationChallenge,
		httpMethod:     http.MethodPost,
		path:           p.challengePath,
		body:           body,
		idempotencyKey: completion.ProviderID,
	})
	if err != nil {
		return appport.ChargeResult{}, err
	}

	return toChargeResult(outcome)
}

type chargeBody struct {
	IntentID      string `json:"intent_id"`
	AmountMinor   int64  `json:"amount_minor"`
	AssetCode     string `json:"asset_code"`
	Method        string `json:"method"`
	InstrumentRef string `json:"instrument_ref"`
}

type refundBody struct {
	ProviderID  string `json:"provider_id"`
	AmountMinor int64  `json:"amount_minor"`
}

type challengeBody struct {
	ProviderID string `json:"provider_id"`
	Succeeded  bool   `json:"succeeded"`
}

func (p *Processor) policyFor(method valueobject.PaymentMethod) (MethodPolicy, error) {
	policy, ok := p.methods[method]
	if !ok {
		return MethodPolicy{}, entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	return policy, nil
}

// SettlementLag returns the operator-configured window for a rail. The base
// config ships the values documented in docs/money-flow.md §5; overlays may
// change them, and an unconfigured rail fails closed.
func (p *Processor) SettlementLag(method valueobject.PaymentMethod) (SettlementWindow, error) {
	window, ok := p.settlements[method]
	if !ok {
		return SettlementWindow{}, entity.NewError(CodeSettlementUnsupported, msgSettlementUnsupported)
	}

	return window, nil
}

func (p *Processor) callOutcome(
	ctx context.Context,
	operation string,
	policy MethodPolicy,
	idempotencyKey string,
	req providerRequest,
) (providerOutcome, error) {
	resp, err := p.execute(ctx, operation, policy, idempotencyKey, func(callCtx context.Context) (providerResponse, error) {
		return p.provider.Do(callCtx, req)
	})
	if err != nil {
		return providerOutcome{}, err
	}

	return parseOutcome(resp.body, p.maxResponseBytes)
}

// execute runs the classified retry loop. Each attempt checks the breaker
// before spending a permit, acquires exactly one permit, then performs one
// breaker-wrapped provider call. An already-open breaker does no work.
func (p *Processor) execute(
	ctx context.Context,
	operation string,
	policy MethodPolicy,
	idempotencyKey string,
	call func(context.Context) (providerResponse, error),
) (providerResponse, error) {
	execCtx := ctx

	if policy.Timeout > 0 {
		var cancel context.CancelFunc

		execCtx, cancel = context.WithTimeout(ctx, policy.Timeout)
		defer cancel()
	}

	var resp providerResponse

	err := infraresilience.Execute(
		execCtx,
		p.retrySleep,
		policy.Retry,
		idempotencyKey != "",
		idempotencyKey,
		classifyFailure,
		func(attemptCtx context.Context) error {
			if policy.Breaker.State() == kernelres.StateOpen {
				return &kernelres.PermanentError{
					Err: entity.NewError(CodeProviderUnavailable, msgBreakerOpen),
				}
			}

			if err := p.egress.Wait(attemptCtx, egressProvider, operation); err != nil {
				if errors.Is(err, context.Canceled) {
					return &kernelres.PermanentError{Err: context.Canceled}
				}

				return &kernelres.PermanentError{Err: egressFailure(err)}
			}

			return policy.Breaker.Execute(attemptCtx, operation, idempotencyKey, func(callCtx context.Context) error {
				got, err := call(callCtx)
				if err != nil {
					return err
				}

				resp = got

				return nil
			})
		},
	)
	if err != nil {
		return providerResponse{}, normalizeFailure(err)
	}

	return resp, nil
}

func validateCharge(req appport.ChargeRequest) error {
	switch {
	case strings.TrimSpace(string(req.TenantID)) == "":
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	case strings.TrimSpace(req.IntentID) == "":
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	case req.AmountMinor <= 0:
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	case strings.TrimSpace(string(req.AssetCode)) == "":
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	case strings.TrimSpace(req.IdempotencyKey) == "":
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	if _, err := valueobject.MethodCapabilities(req.Method); err != nil {
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	ref := strings.TrimSpace(req.InstrumentRef)
	if ref == "" || len(ref) > 256 || looksLikePAN(ref) {
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	return nil
}

func validateRefund(req appport.RefundChargeRequest) error {
	if strings.TrimSpace(string(req.TenantID)) == "" ||
		strings.TrimSpace(req.ProviderID) == "" ||
		req.AmountMinor <= 0 ||
		strings.TrimSpace(req.IdempotencyKey) == "" {
		return entity.NewError(CodeInvalidRequest, msgInvalidRequest)
	}

	return nil
}

// effectiveTimeout uses the tightest positive bound; a non-positive caller
// timeout falls back to the configured value, never to an unbounded wait.
func effectiveTimeout(requested time.Duration, configured time.Duration) time.Duration {
	if requested <= 0 || requested > configured {
		return configured
	}

	return requested
}

func classifyFailure(err error) kernelres.Class {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, infraresilience.ErrBreakerOpen) {
		return kernelres.Permanent
	}

	if coded, ok := errors.AsType[*entity.Error](err); ok && coded.Code == CodeOutcomeUnknown {
		return kernelres.Permanent
	}

	return kernelres.DefaultClassifier(err)
}

func normalizeFailure(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut)
	}

	if coded, ok := errors.AsType[*entity.Error](err); ok {
		return coded
	}

	return entity.NewError(CodeProviderUnavailable, msgProviderDown)
}

// egressFailure maps an admission denial or limiter-store failure to a typed
// failure while retaining only the safe egress code for diagnosis.
func egressFailure(err error) *entity.Error {
	if coded, ok := errors.AsType[*entity.Error](err); ok {
		return entity.NewError(CodeEgressUnavailable, msgEgressFailed+" ("+coded.Code+")")
	}

	return entity.NewError(CodeEgressUnavailable, msgEgressFailed)
}

const msgInvalidRequest = "payments: request is invalid"
