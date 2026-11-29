package payments

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/kadekutama/go-template/internal/domain/entity"
	"github.com/kadekutama/go-template/internal/domain/valueobject"
	"github.com/kadekutama/go-template/internal/infrastructure/httpclient"
	kernelres "github.com/kadekutama/go-template/internal/shared/kernel/resilience"
)

// providerRequest is the package-private provider seam. Both the live HTTP
// adapter and the sandbox implement it; no provider SDK type appears here.
type providerRequest struct {
	operation      string
	httpMethod     string
	path           string
	body           []byte
	idempotencyKey string
	method         valueobject.PaymentMethod
}

// providerResponse is the raw, size-capped provider answer.
type providerResponse struct {
	statusCode int
	body       []byte
}

type provider interface {
	Do(ctx context.Context, req providerRequest) (providerResponse, error)
}

// liveProvider performs credentialed HTTP calls against the configured
// processor origin. The credential is held in memory only and never attached
// to an error or log line.
type liveProvider struct {
	endpoint         *url.URL
	apiKey           string
	httpClient       httpclient.Doer
	maxResponseBytes int64
}

func newLiveProvider(params Params) (*liveProvider, error) {
	endpoint, err := url.Parse(strings.TrimRight(params.BaseURL, "/"))
	if err != nil || endpoint.Scheme == "" || endpoint.Host == "" {
		return nil, configError("payments: base url is invalid")
	}

	return &liveProvider{
		endpoint:         endpoint,
		apiKey:           params.APIKey,
		httpClient:       params.HTTPClient,
		maxResponseBytes: params.MaxResponseBytes,
	}, nil
}

func (p *liveProvider) Do(ctx context.Context, req providerRequest) (providerResponse, error) {
	endpoint := *p.endpoint
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + req.path

	if req.operation == operationStatus && req.idempotencyKey != "" {
		query := endpoint.Query()
		query.Set("idempotency_key", req.idempotencyKey)
		endpoint.RawQuery = query.Encode()
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.httpMethod, endpoint.String(), bytes.NewReader(req.body))
	if err != nil {
		return providerResponse{}, &kernelres.PermanentError{
			Err: entity.NewError(CodeInvalidRequest, msgRequestFailed),
		}
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	if req.idempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", req.idempotencyKey)
	}

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return providerResponse{}, &kernelres.PermanentError{
				Err: entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut),
			}
		}

		if errors.Is(err, context.Canceled) {
			return providerResponse{}, &kernelres.PermanentError{Err: err}
		}

		return providerResponse{}, &kernelres.RetryableError{
			Err: entity.NewError(CodeProviderUnavailable, msgRequestFailed),
		}
	}

	defer func() { _ = resp.Body.Close() }()

	maxRead := p.maxResponseBytes
	if maxRead < math.MaxInt64 {
		maxRead++
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRead))
	if err != nil {
		return providerResponse{}, readFailure(err)
	}

	if int64(len(body)) > p.maxResponseBytes {
		return providerResponse{}, &kernelres.PermanentError{
			Err: entity.NewError(CodeInvalidResponse, msgResponseRead),
		}
	}

	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated ||
		resp.StatusCode == http.StatusAccepted {
		return providerResponse{statusCode: resp.StatusCode, body: body}, nil
	}

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
		return providerResponse{}, &kernelres.RetryableError{
			Err: entity.NewError(CodeProviderUnavailable, msgProviderDown),
		}
	}

	// Processors commonly use 402 for a card decline. A parseable decline
	// outcome must reach the caller as FAILED + DeclineCode, not be discarded
	// as a generic rejection; a 402 error envelope stays a rejection.
	if resp.StatusCode == http.StatusPaymentRequired {
		outcome, parseErr := parseOutcome(body, p.maxResponseBytes)
		if parseErr == nil && outcome.status == string(valueobject.PaymentFailed) {
			return providerResponse{statusCode: resp.StatusCode, body: body}, nil
		}
	}

	return providerResponse{}, &kernelres.PermanentError{
		Err: entity.NewError(CodeProviderRejected, msgProviderRejected),
	}
}

// readFailure classifies a body-read fault after response headers arrived.
// Money operations must not be blind-retried at this point: a deadline becomes
// OUTCOME_UNKNOWN (resolved via GetStatus), caller cancellation propagates, and
// every other read failure is terminal with a typed invalid-response error.
func readFailure(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &kernelres.PermanentError{Err: entity.NewError(CodeOutcomeUnknown, msgFetchTimedOut)}
	}

	if errors.Is(err, context.Canceled) {
		return &kernelres.PermanentError{Err: err}
	}

	return &kernelres.PermanentError{Err: entity.NewError(CodeInvalidResponse, msgResponseRead)}
}
