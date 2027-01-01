package lifecycle

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/InfinRatio/a1o-platform/model"
	"github.com/InfinRatio/a1o-platform/relay/billing"
)

// attemptTelemetry starts immediately before dispatch, not at channel
// selection or reservation. A failed quota check is not an upstream failure.
type attemptTelemetry struct {
	channelID    int
	model        string
	start        time.Time
	status       int
	firstByte    *int64
	transportErr error
}

func (t *attemptTelemetry) begin() { t.start = time.Now() }

type observedBody struct {
	io.ReadCloser
	telemetry *attemptTelemetry
}

func (b observedBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	if n > 0 && b.telemetry.firstByte == nil {
		elapsed := time.Since(b.telemetry.start).Milliseconds()
		b.telemetry.firstByte = &elapsed
	}
	return n, err
}

func (t *attemptTelemetry) observe(response *http.Response) {
	if response != nil {
		t.status = response.StatusCode
		if response.Body != nil {
			response.Body = observedBody{response.Body, t}
		}
	}
}

func (t *attemptTelemetry) finish(ctx context.Context, result attemptOutcome, reservation *billing.NativeReservation) {
	if t.start.IsZero() {
		return
	}
	status := t.status
	if status == 0 && result.err != nil {
		status = result.err.Status
	}
	category := "success"
	var netErr net.Error
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		category = "cancelled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(t.transportErr, context.DeadlineExceeded), errors.As(t.transportErr, &netErr) && netErr.Timeout():
		category = "timeout"
	case t.transportErr != nil:
		category = "transport_error"
	case status == http.StatusTooManyRequests:
		category = "rate_limited"
	case status > 0 && (status < 200 || status >= 300):
		category = "http_error"
	case result.err != nil || result.retry:
		category = "protocol_error"
	default:
		if settlement, ok := reservation.Settlement(); ok && settlement.Interrupted {
			category = "interrupted"
		}
	}
	model.RecordUpstreamAttempt(context.WithoutCancel(ctx), &model.Log{
		ChannelId: t.channelID, ModelName: t.model,
		ElapsedTime: time.Since(t.start).Milliseconds(), AttemptStatus: status,
		AttemptOutcome: category, AttemptRetry: result.retry, FirstByteMS: t.firstByte,
	})
}
