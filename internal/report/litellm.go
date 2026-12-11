package report

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"

	"monitor/internal/litellm"
)

const (
	activityPath     = "/user/daily/activity"
	activityPageSize = 1000
	maxActivityPages = 20
)

// errNoDailyAPI: this LiteLLM has no daily activity endpoint (older version).
var errNoDailyAPI = errors.New("no daily activity API")

// activityPage names the only fields read from LiteLLM's daily activity. The
// rest of the answer (api_key_breakdown, api_keys, teams, entities: key
// hashes and user ids) is never decoded, kept or passed on.
type activityPage struct {
	Results []struct {
		Date      string `json:"date"`
		Breakdown struct {
			ModelGroups map[string]struct {
				Metrics struct {
					Spend            *float64 `json:"spend"`
					APIRequests      *float64 `json:"api_requests"`
					TotalTokens      *float64 `json:"total_tokens"`
					PromptTokens     *float64 `json:"prompt_tokens"`
					CompletionTokens *float64 `json:"completion_tokens"`
				} `json:"metrics"`
			} `json:"model_groups"`
		} `json:"breakdown"`
	} `json:"results"`
	Metadata struct {
		TotalPages int  `json:"total_pages"`
		HasMore    bool `json:"has_more"`
	} `json:"metadata"`
}

// readLiteLLM reads spend, requests and tokens per model group for each day
// from from to to ("YYYY-MM-DD", LiteLLM's UTC days), paging up to
// maxActivityPages.
func readLiteLLM(ctx context.Context, client *litellm.Client, from, to string) (map[string]Values, error) {
	days := map[string]Values{}
	for page := 1; page <= maxActivityPages; page++ {
		body, err := client.Get(ctx, activityPath, url.Values{
			"start_date": {from}, "end_date": {to},
			"page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(activityPageSize)},
		})
		if litellm.IsNotFound(err) {
			return nil, errNoDailyAPI
		}
		if err != nil {
			return nil, err
		}
		var parsed activityPage
		if json.Unmarshal(body, &parsed) != nil {
			// the error never quotes LiteLLM's text
			return nil, errors.New("LiteLLM " + activityPath + ": unexpected response")
		}
		for _, r := range parsed.Results {
			if t, err := time.Parse(dateLayout, r.Date); err != nil || t.Format(dateLayout) != r.Date {
				continue
			}
			for group, m := range r.Breakdown.ModelGroups {
				if !goodKey(group) {
					continue
				}
				if days[r.Date] == nil {
					days[r.Date] = Values{}
				}
				metrics := m.Metrics
				if metrics.Spend != nil {
					days[r.Date].add(Spend, group, *metrics.Spend)
				}
				if metrics.APIRequests != nil {
					days[r.Date].add(GatewayRequests, group, *metrics.APIRequests)
				}
				switch {
				case metrics.TotalTokens != nil:
					days[r.Date].add(GatewayTokens, group, *metrics.TotalTokens)
				case metrics.PromptTokens != nil || metrics.CompletionTokens != nil:
					days[r.Date].add(GatewayTokens, group, deref(metrics.PromptTokens)+deref(metrics.CompletionTokens))
				}
			}
		}
		if !parsed.Metadata.HasMore || page >= parsed.Metadata.TotalPages {
			break
		}
	}
	return days, nil
}

func deref(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}
