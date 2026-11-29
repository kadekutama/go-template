package payments

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kadekutama/go-template/internal/domain/entity"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
	"github.com/kadekutama/go-template/internal/shared/kernel/sleep"
	"github.com/kadekutama/go-template/pkg/jsonparser"
)

const sandboxIDMaxLen = 64

// Sandbox outcome suffixes let tests and local tooling select a deterministic
// provider answer without credentials. Any other key resolves to "approve".
const (
	sandboxApprove      = "approve"
	sandboxDecline      = "decline"
	sandboxInsufficient = "insufficient"
	sandboxTimeout      = "timeout"
	sandboxChallenge    = "challenge"
)

// sandboxProvider is a config-selected dev/test provider, not a Go test
// double. It holds no credential and produces scripted, repeatable answers.
type sandboxProvider struct {
	source  string
	latency time.Duration
	sleeper sleep.Sleeper
}

func newSandboxProvider(params Params) *sandboxProvider {
	sleeper := params.Sleeper
	if sleeper == nil {
		sleeper = sleep.TimerSleeper{}
	}

	return &sandboxProvider{
		source:  params.Source,
		latency: params.SandboxLatency,
		sleeper: sleeper,
	}
}

func (p *sandboxProvider) Do(ctx context.Context, req providerRequest) (providerResponse, error) {
	if p.latency > 0 {
		if err := p.applyLatency(ctx); err != nil {
			return providerResponse{}, err
		}
	}

	outcome := sandboxOutcome(req.idempotencyKey)

	// A status lookup resolves an earlier scripted timeout to a final answer;
	// a failed 3DS challenge resolves to a decline instead of a capture.
	switch req.operation {
	case operationStatus:
		if outcome == sandboxTimeout {
			outcome = sandboxApprove
		}
	case operationChallenge:
		var completion challengeBody
		if err := jsonparser.Unmarshal(req.body, &completion); err == nil && !completion.Succeeded {
			outcome = sandboxDecline
		}
	}

	if outcome == sandboxTimeout {
		return providerResponse{}, &kernelres.PermanentError{
			Err: entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut),
		}
	}

	body, err := jsonparser.Marshal(sandboxOutcomeBody{
		ID:             "sandbox_" + sanitizeSandboxID(req.idempotencyKey),
		Status:         sandboxStatus(outcome),
		Source:         p.source,
		DeclineCode:    sandboxDeclineCode(outcome),
		ReturnURL:      sandboxReturnURL(outcome),
		ClientToken:    sandboxClientToken(outcome),
		Exemption:      sandboxExemption(outcome),
		RequiresAction: outcome == sandboxChallenge,
	})
	if err != nil {
		return providerResponse{}, &kernelres.PermanentError{
			Err: entity.NewError(CodeInvalidResponse, msgRequestFailed),
		}
	}

	return providerResponse{statusCode: http.StatusOK, body: body}, nil
}

func (p *sandboxProvider) applyLatency(ctx context.Context) error {
	err := p.sleeper.Sleep(ctx, p.latency)
	if err == nil {
		return nil
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return &kernelres.PermanentError{Err: entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut)}
	}

	if errors.Is(err, context.Canceled) {
		return &kernelres.PermanentError{Err: err}
	}

	return &kernelres.RetryableError{Err: entity.NewError(CodeProviderUnavailable, msgRequestFailed)}
}

type sandboxOutcomeBody struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Source         string `json:"source"`
	DeclineCode    string `json:"decline_code,omitempty"`
	ReturnURL      string `json:"return_url,omitempty"`
	ClientToken    string `json:"client_token,omitempty"`
	Exemption      string `json:"exemption,omitempty"`
	RequiresAction bool   `json:"requires_action"`
}

// sandboxOutcome reads the trailing scripted suffix of the idempotency key.
// The key remains the provider-side dedupe identity; the suffix is only a
// deterministic test-script selector.
func sandboxOutcome(idempotencyKey string) string {
	key := strings.TrimSpace(idempotencyKey)
	for _, outcome := range []string{sandboxChallenge, sandboxInsufficient, sandboxDecline, sandboxTimeout} {
		if strings.HasSuffix(key, "-"+outcome) {
			return outcome
		}
	}

	return sandboxApprove
}

func sandboxStatus(outcome string) string {
	switch outcome {
	case sandboxDecline, sandboxInsufficient:
		return statusFailed
	case sandboxChallenge:
		return statusRequiresAction
	default:
		return statusCaptured
	}
}

func sandboxDeclineCode(outcome string) string {
	if outcome == sandboxInsufficient {
		return "insufficient_funds"
	}

	if outcome == sandboxDecline {
		return "card_declined"
	}

	return ""
}

func sandboxReturnURL(outcome string) string {
	if outcome == sandboxChallenge {
		return "https://sandbox.local/3ds/return"
	}

	return ""
}

func sandboxClientToken(outcome string) string {
	if outcome == sandboxChallenge {
		return "sandbox-client-token"
	}

	return ""
}

func sandboxExemption(outcome string) string {
	if outcome == sandboxChallenge {
		return "low_value"
	}

	return ""
}

func sanitizeSandboxID(key string) string {
	replacer := strings.NewReplacer("-", "_", ":", "_", " ", "_")

	id := replacer.Replace(strings.ToLower(key))
	if len(id) > sandboxIDMaxLen {
		id = id[:sandboxIDMaxLen]
	}

	if id == "" {
		return "unknown"
	}

	return id
}
