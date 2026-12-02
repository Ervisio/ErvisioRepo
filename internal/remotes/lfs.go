package remotes

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client of the Git LFS server of a remote (the batch API with the basic
// transfer adapter), for the imports: download only. Credentials go to
// the host of the remote only; the hrefs of the batch answer may point
// elsewhere (object storage, presigned URLs) and then get just the
// headers the answer gives. The address guard applies to every
// connection.

const (
	lfsMediaType = "application/vnd.git-lfs+json"
	lfsTimeout   = time.Minute
	// maxLFSBatch bounds the objects of one batch request.
	maxLFSBatch = 100
)

// ErrNoLFS: the remote has no LFS server, or does not serve LFS objects.
var ErrNoLFS = errors.New("the remote has no Git LFS server")

// LFSObject is an object of a batch request.
type LFSObject struct {
	OID  string `json:"oid"`
	Size int64  `json:"size"`
}

// LFSAction is the download action of an object.
type LFSAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}

// LFSResult is the answer of the batch API for one object: an action, or
// an error (Code 404: the remote does not have it).
type LFSResult struct {
	OID     string `json:"oid"`
	Size    int64  `json:"size"`
	Actions struct {
		Download *LFSAction `json:"download"`
	} `json:"actions"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// LFSClient reads the LFS objects of a remote.
type LFSClient struct {
	r        *Remote
	endpoint *url.URL
	// header authenticates the batch requests: the credential of an https
	// remote, or what git-lfs-authenticate gave for an ssh one.
	header map[string]string
	http   *http.Client
}

// LFS opens the LFS server of the remote: <url>.git/info/lfs for https,
// the endpoint git-lfs-authenticate gives over SSH for ssh.
func (r *Remote) LFS(ctx context.Context) (*LFSClient, error) {
	c := &LFSClient{r: r, http: r.s.client(lfsTimeout, 3), header: map[string]string{}}
	if r.URL.Scheme == "ssh" {
		href, header, err := r.lfsAuthenticate(ctx)
		if err != nil {
			return nil, err
		}
		u, err := url.Parse(href)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, errors.New("git-lfs-authenticate gave an invalid LFS endpoint")
		}
		c.endpoint, c.header = u, header
		return c, nil
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	if !strings.HasSuffix(path, ".git") {
		path += ".git"
	}
	u, err := url.Parse(r.URL.WebBase() + path + "/info/lfs")
	if err != nil {
		return nil, fmt.Errorf("LFS endpoint: %w", err)
	}
	if r.URL.Scheme == "http" {
		u.Scheme = "http"
	}
	c.endpoint = u
	if r.Kind == KindToken || r.Kind == KindBasic {
		user := r.basicUser()
		if r.Kind == KindBasic {
			user = r.username
		}
		c.header["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+r.secret))
	}
	return c, nil
}

// lfsAuthenticate runs git-lfs-authenticate on the SSH server of the
// remote with its key.
func (r *Remote) lfsAuthenticate(ctx context.Context) (string, map[string]string, error) {
	if r.Kind != KindSSH {
		return "", nil, errors.New("an ssh URL needs an SSH credential")
	}
	hostKey, err := r.pinnedHostKey(ctx)
	if err != nil {
		return "", nil, err
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" || strings.ContainsAny(path, "'\\\n\r\x00 ") {
		return "", nil, errors.New("the repository path cannot be sent to git-lfs-authenticate")
	}
	client, err := sshClient(ctx, r.s.guard, r.URL.Host, r.sshPort(), r.URL.User, []byte(r.secret), hostKey)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = client.Close() }()
	sess, err := client.NewSession()
	if err != nil {
		return "", nil, fmt.Errorf("ssh session: %w", err)
	}
	defer func() { _ = sess.Close() }()
	var stdout, stderr bytes.Buffer
	sess.Stdout, sess.Stderr = &stdout, &stderr
	done := make(chan error, 1)
	go func() { done <- sess.Run("git-lfs-authenticate '" + path + "' download") }()
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-time.After(lfsTimeout):
		return "", nil, errors.New("git-lfs-authenticate timed out")
	case err := <-done:
		if err != nil {
			return "", nil, fmt.Errorf("%w: git-lfs-authenticate failed", ErrNoLFS)
		}
	}
	var out struct {
		Href   string            `json:"href"`
		Header map[string]string `json:"header"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil || out.Href == "" {
		return "", nil, errors.New("git-lfs-authenticate gave no LFS endpoint")
	}
	return out.Href, out.Header, nil
}

// Batch asks the download actions of objs (at most 100).
func (c *LFSClient) Batch(ctx context.Context, objs []LFSObject) ([]LFSResult, error) {
	if len(objs) > maxLFSBatch {
		return nil, fmt.Errorf("LFS batch: at most %d objects", maxLFSBatch)
	}
	body, err := json.Marshal(map[string]any{"operation": "download", "transfers": []string{"basic"},
		"objects": objs, "hash_algo": "sha256"})
	if err != nil {
		return nil, fmt.Errorf("LFS batch request: %w", err)
	}
	target := c.endpoint.JoinPath("objects", "batch").String()
	for attempt := 0; ; attempt++ {
		status, hdr, data, err := c.post(ctx, target, body)
		if err != nil {
			return nil, err
		}
		switch {
		case status >= 200 && status <= 299:
			var out struct {
				Objects []LFSResult `json:"objects"`
			}
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, fmt.Errorf("LFS batch response: %w", err)
			}
			return out.Objects, nil
		case status == http.StatusNotFound, status == http.StatusNotImplemented:
			return nil, ErrNoLFS
		case status == http.StatusUnauthorized, status == http.StatusForbidden && hdr.Get("Retry-After") == "":
			return nil, ErrAuth
		}
		wait, again := retryAfter(status, hdr, apiMessage(data), attempt)
		if !again || attempt+1 >= apiRetries || wait > maxRateWait {
			return nil, fmt.Errorf("LFS batch: HTTP %d", status)
		}
		if err := waitFor(ctx, sleep, c.r.Provider, status, wait); err != nil {
			return nil, fmt.Errorf("LFS batch: %w", err)
		}
	}
}

func (c *LFSClient) post(ctx context.Context, target string, body []byte) (int, http.Header, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, lfsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("LFS batch request: %w", err)
	}
	req.Header.Set("Accept", lfsMediaType)
	req.Header.Set("Content-Type", lfsMediaType)
	req.Header.Set("User-Agent", "ErvisioRepo")
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("LFS batch: %w", urlError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("LFS batch: %w", err)
	}
	return resp.StatusCode, resp.Header, data, nil
}

// Download streams the object of res to fn. The headers of the action
// authenticate it when the batch answer gives some; otherwise the
// credential of the remote goes along only when the href is on the host
// of the LFS endpoint over https.
func (c *LFSClient) Download(ctx context.Context, res LFSResult, fn func(io.Reader) error) error {
	a := res.Actions.Download
	if a == nil {
		return errors.New("no download action")
	}
	u, err := url.Parse(a.Href)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || c.endpoint.Scheme != "http")) {
		return errors.New("invalid download URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("LFS download request: %w", err)
	}
	req.Header.Set("User-Agent", "ErvisioRepo")
	switch {
	case len(a.Header) > 0:
		for k, v := range a.Header {
			req.Header.Set(k, v)
		}
	case strings.EqualFold(u.Host, c.endpoint.Host) && u.Scheme == c.endpoint.Scheme:
		for k, v := range c.header {
			req.Header.Set(k, v)
		}
	}
	hc := c.r.s.client(lfsTimeout, 5)
	hc.Timeout = 0 // objects can be large: ctx bounds the transfer
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("LFS download: %w", urlError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("LFS download: HTTP %d", resp.StatusCode)
	}
	return fn(resp.Body)
}
