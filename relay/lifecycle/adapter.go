package lifecycle

import (
	"context"
	"net/http"

	"github.com/InfinRatio/a1o-platform/common/logger"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/native"
)

// AdapterResult describes one provider-specific attempt. Legacy provider
// adapters own their wire conversion, while the shared lifecycle owns channel
// retry and quota settlement.
type AdapterResult struct {
	Response      *http.Response
	Usage         native.Usage
	OutputStarted bool
	Err           *HTTPError
}

type AdapterAttempt func(channel Channel, mappedModel string) AdapterResult

// ForwardAdapter runs provider-specific transports under the same retry and
// once-only reservation rules as native forwarding. An attempt may retry only
// if it failed before writing to the client. Fixed-quota operations (provider
// image formats) reserve and settle their exact amount per attempt.
func ForwardAdapter(ctx context.Context, input Request, attempt AdapterAttempt) *HTTPError {
	return forwardAdapter(ctx, nil, input, attempt)
}

// ForwardFixedAdapter settles a converted response through the native fixed-quota path.
func ForwardFixedAdapter(ctx context.Context, dst http.ResponseWriter, input Request, attempt AdapterAttempt) *HTTPError {
	return forwardAdapter(ctx, dst, input, attempt)
}

func forwardAdapter(ctx context.Context, dst http.ResponseWriter, input Request, attempt AdapterAttempt) *HTTPError {
	if input.Channel.ID == 0 {
		return &HTTPError{Status: http.StatusBadRequest, Message: "channel was not selected"}
	}
	if input.Principal.Group == "" {
		group, err := model.CacheGetUserGroup(input.Principal.UserID)
		if err != nil {
			return &HTTPError{Status: http.StatusInternalServerError, Message: "failed to load user group"}
		}
		input.Principal.Group = group
	}
	settlementContext := context.WithoutCancel(ctx)
	remaining := max(0, input.RetryLimit)
	tried := make(map[int]bool)
	channel := input.Channel
	for {
		tried[channel.ID] = true
		mappedModel := input.Model
		if replacement := channel.ModelMapping[input.Model]; replacement != "" {
			mappedModel = replacement
		}
		// Provider adapters cannot know their upstream protocol at reserve
		// time, so the system prompt always joins the estimate here.
		reservation, err := reserveFor(ctx, input, channel, mappedModel, channel.SystemPrompt != "")
		if err != nil {
			return &HTTPError{Status: http.StatusForbidden, Message: err.Error()}
		}
		telemetry := attemptTelemetry{channelID: channel.ID, model: mappedModel}
		telemetry.begin()
		result := attempt(channel, mappedModel)
		if result.Response != nil {
			telemetry.observe(result.Response)
		}
		if result.Err != nil {
			if result.OutputStarted {
				if input.FixedQuota > 0 {
					reservation.SettleDirect(settlementContext, input.FixedQuota, 0, true)
				} else {
					reservation.Settle(settlementContext, result.Usage, input.Stream, true)
				}
				notifySettlement(input, reservation)
				logger.Errorf(settlementContext, "provider response interrupted on channel %d: %s", channel.ID, result.Err.Message)
				telemetry.finish(ctx, attemptOutcome{err: result.Err}, reservation)
				return nil
			}
			reservation.Refund(settlementContext)
			if Retryable(result.Err.Status, false, input.Principal.SpecificChannel, ctx.Err() != nil) {
				if next, ok := selectRetry(ctx, input, channel, tried, &remaining); ok {
					telemetry.finish(ctx, attemptOutcome{err: result.Err, retry: true}, reservation)
					channel = next
					continue
				}
			}
			telemetry.finish(ctx, attemptOutcome{err: result.Err}, reservation)
			return result.Err
		}
		if dst != nil && result.Response != nil {
			httpErr := settleFixedQuota(ctx, settlementContext, dst, result.Response, input, reservation, channel)
			notifySettlement(input, reservation)
			telemetry.finish(ctx, attemptOutcome{err: httpErr}, reservation)
			return httpErr
		}
		if input.FixedQuota > 0 {
			reservation.SettleDirect(settlementContext, input.FixedQuota, 0, ctx.Err() != nil)
		} else {
			reservation.Settle(settlementContext, result.Usage, input.Stream,
				ctx.Err() != nil || (input.Stream && !result.Usage.Complete))
		}
		notifySettlement(input, reservation)
		telemetry.finish(ctx, attemptOutcome{}, reservation)
		return nil
	}
}
