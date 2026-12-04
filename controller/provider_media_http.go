package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/infinmalum/a1o-platform/common/client"
)

func mediaUpstream(ctx context.Context, method, base, path string, body io.Reader, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	var transport http.RoundTripper
	if client.HTTPClient != nil {
		transport = client.HTTPClient.Transport
	}
	upstream := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return upstream.Do(req)
}

func mediaJSONRequest(ctx context.Context, method, base, path string, input any, headers http.Header) (*http.Response, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
		headers.Set("Content-Type", "application/json")
	}
	return mediaUpstream(ctx, method, base, path, body, headers)
}

func readMediaBody(body io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("media response exceeds limit")
	}
	return data, err
}

func decodeMediaJSON(response *http.Response, limit int64, dst any) error {
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("media provider HTTP %d", response.StatusCode)
	}
	data, err := readMediaBody(response.Body, limit)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}
