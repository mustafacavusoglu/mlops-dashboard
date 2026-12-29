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
	// maxActivityPages bounds one request's answer: 20 000 rows.
	maxActivityPages = 20
	// chunkDays is how many days one read asks for. LiteLLM pages over its
	// rows (user × key × model × day), not over days, so the page limit is
	// 20 000 rows per chunk: a refresh is 2 chunks, a month 4 or 5.
	chunkDays = 7
	// litellmRefreshDays is how many UTC days, today included, every refresh
	// asks LiteLLM for (Thanos: readDays); the daily resync re-reads the rest.
	litellmRefreshDays = 14
)

var (
	// errNoDailyAPI: this LiteLLM has no daily activity endpoint (older version).
	errNoDailyAPI = errors.New("no daily activity API")
	// errIncomplete: LiteLLM had more pages than maxActivityPages. A part of an
	// answer is never used: a resync would take it for the whole month.
	errIncomplete = errors.New("LiteLLM " + activityPath + ": answer longer than the page limit")
)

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

// readLiteLLMChunks reads the UTC days from from to to in chunkDays-day
// chunks, one after another. A chunk that fails or is cut (errIncomplete)
// fails the whole read: the caller keeps its stored figures.
func readLiteLLMChunks(ctx context.Context, client *litellm.Client, from, to time.Time) (map[string]Values, error) {
	days := map[string]Values{}
	for start := from; !start.After(to); start = start.AddDate(0, 0, chunkDays) {
		end := start.AddDate(0, 0, chunkDays-1)
		if end.After(to) {
			end = to
		}
		first, last := start.Format(dateLayout), end.Format(dateLayout)
		part, err := readLiteLLM(ctx, client, first, last)
		if err != nil {
			return nil, err
		}
		for day, values := range part {
			if day >= first && day <= last { // each day from its own chunk only
				days[day] = values
			}
		}
	}
	return days, nil
}

// readLiteLLM reads spend, requests and tokens per model group for each day
// from from to to ("YYYY-MM-DD", LiteLLM's UTC days), paging up to
// maxActivityPages; an answer with more pages is errIncomplete.
func readLiteLLM(ctx context.Context, client *litellm.Client, from, to string) (map[string]Values, error) {
	days := map[string]Values{}
	for page := 1; ; page++ {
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
		// no "results" is not an empty answer: a resync would clear a month on it
		if json.Unmarshal(body, &parsed) != nil || parsed.Results == nil {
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
			return days, nil
		}
		if page == maxActivityPages {
			return nil, errIncomplete
		}
	}
}

func deref(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}
