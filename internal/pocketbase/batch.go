package pocketbase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/henriquemanduca/mia/internal/domain"
)

const (
	batchPath      = "/api/batch"
	batchChunkSize = 50
)

var errBatchUnavailable = errors.New("pocketbase batch api unavailable")

type pbBatchRequest struct {
	Method string `json:"method"`
	URL    string `json:"url"`
	Body   any    `json:"body,omitempty"`
}

type pbBatchResponseItem struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func (c *Client) doBatch(ctx context.Context, reqs []pbBatchRequest) error {
	if len(reqs) == 0 {
		return nil
	}
	if c.batchDisabled.Load() {
		return errBatchUnavailable
	}

	status, raw, retryAfter, err := c.doRawJSONWithRetry(
		ctx,
		http.MethodPost,
		batchPath,
		nil,
		map[string]any{"requests": reqs},
		authModeUser,
		"",
		true,
	)
	if err != nil {
		return err
	}

	if status == http.StatusForbidden || status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		c.batchDisabled.Store(true)
		return errBatchUnavailable
	}

	if status == http.StatusBadRequest {
		var pbErr pbErrorResponse
		if json.Unmarshal(raw, &pbErr) == nil {
			if rawReqs := bytes.TrimSpace(pbErr.Data["requests"]); len(rawReqs) > 0 {
				var detail pbFieldErrorDetail
				if json.Unmarshal(rawReqs, &detail) == nil && detail.Code == "validation_length_out_of_range" {
					c.batchDisabled.Store(true)
					return errBatchUnavailable
				}

				var failed map[string]struct {
					Response json.RawMessage `json:"response"`
				}
				if json.Unmarshal(rawReqs, &failed) == nil && len(failed) > 0 {
					keys := make([]string, 0, len(failed))
					for k := range failed {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						respRaw := bytes.TrimSpace(failed[k].Response)
						if len(respRaw) == 0 {
							continue
						}
						var inner struct {
							Status int `json:"status"`
						}
						if json.Unmarshal(respRaw, &inner) == nil && inner.Status >= 400 {
							return mapHTTPError(inner.Status, respRaw, authModeUser, "")
						}
					}
				}
			}
		}
		return mapHTTPError(status, raw, authModeUser, retryAfter)
	}

	if status < 200 || status >= 300 {
		return mapHTTPError(status, raw, authModeUser, retryAfter)
	}

	var results []pbBatchResponseItem
	if err := json.Unmarshal(raw, &results); err != nil {
		return domain.NewNetworkError(fmt.Sprintf("invalid JSON response from batch API: %v", err), err)
	}
	if len(results) != len(reqs) {
		return domain.NewNetworkError(
			fmt.Sprintf("unexpected batch response length: got %d, want %d", len(results), len(reqs)),
			nil,
		)
	}
	for _, item := range results {
		if item.Status < 200 || item.Status >= 300 {
			return mapHTTPError(item.Status, item.Body, authModeUser, "")
		}
	}
	return nil
}
