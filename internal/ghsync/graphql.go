package ghsync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Authenticated reports whether the API sends a credential (a connection
// or a token): the GraphQL API refuses anonymous requests.
func (a *API) Authenticated() bool { return a.token != "" || a.source != nil }

// GraphQLError is a GraphQL answer that carries errors.
type GraphQLError struct {
	Messages []string
}

func (e *GraphQLError) Error() string {
	msg := strings.Join(e.Messages, "; ")
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return "GitHub GraphQL: " + msg
}

// graphQLURL is the GraphQL endpoint next to the REST root:
// api.github.com/graphql, or <base>/api/graphql on GitHub Enterprise
// Server.
func (a *API) graphQLURL() string {
	if b, ok := strings.CutSuffix(a.base, "/api/v3"); ok {
		return b + "/api/graphql"
	}
	return a.base + "/graphql"
}

// GraphQL runs query with vars and decodes its data into out. An answer
// with errors is a *GraphQLError, but a primary rate limit (an answer
// with RATE_LIMITED, which GraphQL sends with status 200) is waited for
// and the query sent again, like the refusals of the REST API.
func (a *API) GraphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	payload, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return fmt.Errorf("encode GraphQL request: %w", err)
	}
	for attempt := 0; ; attempt++ {
		resp, err := a.sendURL(ctx, a.http, http.MethodPost, a.graphQLURL(), payload, "application/vnd.github+json")
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody))
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("github GraphQL response: %w", err)
		}
		var body struct {
			Data   json.RawMessage `json:"data"`
			Errors []struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			return fmt.Errorf("github GraphQL response: %w", err)
		}
		if len(body.Errors) == 0 {
			if out == nil || len(body.Data) == 0 {
				return nil
			}
			if err := json.Unmarshal(body.Data, out); err != nil {
				return fmt.Errorf("github GraphQL response: %w", err)
			}
			return nil
		}
		limited := false
		ge := &GraphQLError{}
		for _, e := range body.Errors {
			limited = limited || e.Type == "RATE_LIMITED"
			ge.Messages = append(ge.Messages, e.Message)
		}
		if !limited || attempt >= maxRateRetries {
			return ge
		}
		wait := time.Minute
		if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			wait = max(time.Until(time.Unix(n, 0))+time.Second, time.Second)
		}
		if wait > maxRateWait {
			return &APIError{Status: resp.StatusCode, Message: "GraphQL rate limit exceeded until " +
				time.Now().Add(wait).UTC().Format(time.RFC3339)}
		}
		if err := rateWait(ctx, wait); err != nil {
			return err
		}
	}
}
