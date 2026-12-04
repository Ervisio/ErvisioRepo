// Package codebuild is a minimal AWS CodeBuild client: the four calls the
// Actions reserve of runners needs (StartBuild, BatchGetBuilds, StopBuild,
// BatchGetProjects) over the JSON 1.1 protocol, signed with SigV4 from the
// AWS SDK core module. No CodeBuild SDK module is needed.
package codebuild

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const (
	targetPrefix = "CodeBuild_20161006."
	callTimeout  = 30 * time.Second
	maxBody      = 4 << 20
)

var (
	regionRe  = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]{1,2}$`)
	projectRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{1,254}$`)
	keyIDRe   = regexp.MustCompile(`^[A-Z0-9]{16,128}$`)
)

// ValidRegion reports whether r looks like an AWS region (eu-west-3).
func ValidRegion(r string) bool { return regionRe.MatchString(r) }

// ValidProject reports whether p is a valid CodeBuild project name.
func ValidProject(p string) bool { return projectRe.MatchString(p) }

// ValidAccessKeyID reports whether id looks like an AWS access key id.
func ValidAccessKeyID(id string) bool { return keyIDRe.MatchString(id) }

// Client calls CodeBuild in one region with static credentials.
type Client struct {
	Region      string
	AccessKeyID string
	SecretKey   string
	HTTP        *http.Client
	// Endpoint overrides https://codebuild.<region>.amazonaws.com/.
	Endpoint string
}

// APIError is an error answer of CodeBuild.
type APIError struct {
	Status  int
	Type    string
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("codebuild: %s (HTTP %d)", e.Type, e.Status)
	}
	return fmt.Sprintf("codebuild: %s: %s", e.Type, e.Message)
}

// Throttled reports whether AWS asked to slow down or a limit was hit
// (account concurrency, request rate): retrying later may work.
func (e *APIError) Throttled() bool {
	switch e.Type {
	case "ThrottlingException", "AccountLimitExceededException", "TooManyRequestsException",
		"RequestLimitExceeded", "ServiceUnavailableException":
		return true
	}
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// EnvVar is a plain-text environment variable of a build.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Type  string `json:"type"`
}

// StartInput is one build of a project, with the overrides the reserve uses.
type StartInput struct {
	Project          string
	Buildspec        string
	Env              []EnvVar
	ComputeType      string
	Image            string
	Privileged       bool
	TimeoutMinutes   int
	QueuedMinutes    int
	IdempotencyToken string
}

// Phase is one phase of a build.
type Phase struct {
	PhaseType   string `json:"phaseType"`
	PhaseStatus string `json:"phaseStatus"`
	Contexts    []struct {
		StatusCode string `json:"statusCode"`
		Message    string `json:"message"`
	} `json:"contexts"`
}

// Build is the part of a CodeBuild build the reserve reads.
type Build struct {
	ID           string  `json:"id"`
	Arn          string  `json:"arn"`
	BuildStatus  string  `json:"buildStatus"`
	CurrentPhase string  `json:"currentPhase"`
	Phases       []Phase `json:"phases"`
	Logs         struct {
		DeepLink string `json:"deepLink"`
	} `json:"logs"`
}

// Done reports whether the build ended.
func (b Build) Done() bool { return b.BuildStatus != "" && b.BuildStatus != "IN_PROGRESS" }

// Failure is the first failure message of the build phases.
func (b Build) Failure() string {
	for _, p := range b.Phases {
		if p.PhaseStatus == "" || p.PhaseStatus == "SUCCEEDED" {
			continue
		}
		for _, c := range p.Contexts {
			if m := strings.TrimSpace(c.Message); m != "" {
				return p.PhaseType + ": " + m
			}
		}
		return p.PhaseType + ": " + p.PhaseStatus
	}
	return ""
}

// Project is the environment of a project as CodeBuild reports it.
type Project struct {
	Name        string `json:"name"`
	Arn         string `json:"arn"`
	Environment struct {
		Type           string `json:"type"`
		Image          string `json:"image"`
		ComputeType    string `json:"computeType"`
		PrivilegedMode bool   `json:"privilegedMode"`
	} `json:"environment"`
}

// ErrProjectNotFound is returned by GetProject for an unknown project.
var ErrProjectNotFound = errors.New("codebuild: project not found")

// StartBuild starts one build.
func (c *Client) StartBuild(ctx context.Context, in StartInput) (Build, error) {
	req := map[string]any{
		"projectName":                  in.Project,
		"sourceTypeOverride":           "NO_SOURCE",
		"buildspecOverride":            in.Buildspec,
		"environmentVariablesOverride": in.Env,
		"privilegedModeOverride":       in.Privileged,
	}
	if in.ComputeType != "" {
		req["computeTypeOverride"] = in.ComputeType
	}
	if in.Image != "" {
		req["imageOverride"] = in.Image
	}
	if in.TimeoutMinutes > 0 {
		req["timeoutInMinutesOverride"] = in.TimeoutMinutes
	}
	if in.QueuedMinutes > 0 {
		req["queuedTimeoutInMinutesOverride"] = in.QueuedMinutes
	}
	if in.IdempotencyToken != "" {
		req["idempotencyToken"] = in.IdempotencyToken
	}
	var out struct {
		Build Build `json:"build"`
	}
	if err := c.call(ctx, "StartBuild", req, &out); err != nil {
		return Build{}, err
	}
	return out.Build, nil
}

// GetBuilds reads up to 100 builds; unknown ids are left out.
func (c *Client) GetBuilds(ctx context.Context, ids []string) ([]Build, error) {
	var out struct {
		Builds []Build `json:"builds"`
	}
	if err := c.call(ctx, "BatchGetBuilds", map[string]any{"ids": ids}, &out); err != nil {
		return nil, err
	}
	return out.Builds, nil
}

// StopBuild stops a build.
func (c *Client) StopBuild(ctx context.Context, id string) error {
	return c.call(ctx, "StopBuild", map[string]any{"id": id}, nil)
}

// GetProject reads one project.
func (c *Client) GetProject(ctx context.Context, name string) (Project, error) {
	var out struct {
		Projects []Project `json:"projects"`
	}
	if err := c.call(ctx, "BatchGetProjects", map[string]any{"names": []string{name}}, &out); err != nil {
		return Project{}, err
	}
	if len(out.Projects) == 0 {
		return Project{}, ErrProjectNotFound
	}
	return out.Projects[0], nil
}

func (c *Client) call(ctx context.Context, op string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("codebuild %s: encode: %w", op, err)
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = "https://codebuild." + c.Region + ".amazonaws.com/"
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("codebuild %s: %w", op, err)
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", targetPrefix+op)
	sum := sha256.Sum256(body)
	creds := aws.Credentials{AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretKey}
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hex.EncodeToString(sum[:]), "codebuild", c.Region, time.Now()); err != nil {
		return fmt.Errorf("codebuild %s: sign: %w", op, err)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: callTimeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("codebuild %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("codebuild %s: read: %w", op, err)
	}
	if resp.StatusCode != http.StatusOK {
		return apiError(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("codebuild %s: decode: %w", op, err)
	}
	return nil
}

func apiError(status int, data []byte) *APIError {
	var e struct {
		Type     string `json:"__type"`
		Message  string `json:"message"`
		MessageU string `json:"Message"`
	}
	_ = json.Unmarshal(data, &e)
	t := e.Type
	if i := strings.LastIndexAny(t, "#:"); i >= 0 {
		t = t[i+1:]
	}
	if t == "" {
		t = http.StatusText(status)
	}
	msg := e.Message
	if msg == "" {
		msg = e.MessageU
	}
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:500])
	}
	return &APIError{Status: status, Type: t, Message: msg}
}
