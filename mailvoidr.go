// Package mailvoidr is the official Mailvoidr SDK for Go.
//
//	client, err := mailvoidr.New("mailvoidr_live_...") // or "" to read MAILVOIDR_API_KEY
//	email, err := client.Emails.Send(ctx, &mailvoidr.SendEmailParams{
//		From:    "Acme <hello@yourdomain.com>",
//		To:      []string{"jane@example.com"},
//		Subject: "Welcome to Acme",
//		HTML:    "<p>Thanks for signing up!</p>",
//	})
package mailvoidr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Version is the SDK version, sent in the User-Agent header.
const Version = "0.2.0"

const (
	defaultBaseURL = "https://api.mailvoidr.com/api/v1"
	defaultTimeout = 30 * time.Second
	// A full batch takes longer than a single request.
	defaultBatchTimeout = 120 * time.Second
	batchPath           = "/mail/send/batch"
)

// Client talks to the Mailvoidr API. It is safe for concurrent use.
type Client struct {
	Emails    *EmailsService
	Audiences *AudiencesService
	Campaigns *CampaignsService
	// Sandbox needs a test key (mailvoidr_test_...).
	Sandbox *SandboxService

	apiKey       string
	baseURL      string
	timeout      time.Duration
	batchTimeout time.Duration
	maxRetries   int
	http         *http.Client
	backoff      func(attempt int) time.Duration
}

// Option changes a Client setting.
type Option func(*Client)

// WithBaseURL points the client at another API address.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) { c.baseURL = baseURL }
}

// WithTimeout sets the time allowed for each attempt. Default 30 seconds, or 120 for
// Emails.SendBatch; 0 means no limit.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout, c.batchTimeout = d, d }
}

// WithMaxRetries sets how often a request is retried after a network error, 429 or 5xx.
// Default 2. Only reads and sends with an idempotency key are retried, so an
// email is never sent twice.
func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = n }
}

// WithHTTPClient uses your own http.Client, for a proxy or custom transport.
// Redirects are never followed.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// New creates a client. An empty apiKey reads the MAILVOIDR_API_KEY environment variable.
func New(apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		apiKey = os.Getenv("MAILVOIDR_API_KEY")
	}
	if apiKey == "" {
		return nil, &Error{Message: "missing API key: pass it to mailvoidr.New or set MAILVOIDR_API_KEY"}
	}

	c := &Client{
		apiKey:       apiKey,
		baseURL:      defaultBaseURL,
		timeout:      defaultTimeout,
		batchTimeout: defaultBatchTimeout,
		maxRetries:   2,
		http:         &http.Client{},
		backoff:      defaultBackoff,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.baseURL = strings.TrimRight(c.baseURL, "/")
	if c.maxRetries < 0 {
		c.maxRetries = 0
	}

	// Copy, so the caller's client keeps its own redirect policy.
	h := *c.http
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &h

	c.Emails = &EmailsService{c}
	c.Audiences = &AudiencesService{c}
	c.Campaigns = &CampaignsService{c}
	c.Sandbox = &SandboxService{client: c, Messages: &SandboxMessagesService{c}}
	return c, nil
}

// Bool returns a pointer to b, for optional fields such as CreateAudienceParams.DoubleOptIn.
func Bool(b bool) *bool { return &b }

// Error is returned when Mailvoidr rejects a request or cannot be reached.
//
//	var apiErr *mailvoidr.Error
//	if errors.As(err, &apiErr) { ... }
type Error struct {
	// StatusCode is the HTTP status, or 0 when there was no response.
	StatusCode int
	// Message is a plain explanation, usually from the API.
	Message string
	// Errors holds validation messages per field.
	Errors map[string][]string
	// Results says why each email was refused, when SendBatch had none accepted.
	Results []BatchEmailResult
	// Body is the raw response body.
	Body []byte
	// Err is the underlying error, if any.
	Err error
}

func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("mailvoidr: %s (HTTP %d)", e.Message, e.StatusCode)
	}
	return "mailvoidr: " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

type call struct {
	method, path   string
	query          url.Values
	body           any
	idempotencyKey string
}

func (c *Client) do(ctx context.Context, r call, out any) error {
	var payload []byte
	if r.body != nil {
		var err error
		if payload, err = json.Marshal(r.body); err != nil {
			return &Error{Message: "could not encode the request: " + err.Error(), Err: err}
		}
	}
	endpoint := c.baseURL + r.path
	if len(r.query) > 0 {
		endpoint += "?" + r.query.Encode()
	}

	timeout := c.timeout
	if r.path == batchPath {
		timeout = c.batchTimeout
	}
	attempts := 1
	if r.method == http.MethodGet || r.idempotencyKey != "" {
		attempts += c.maxRetries
	}

	for attempt := 1; ; attempt++ {
		status, header, body, err := c.attempt(ctx, r, endpoint, payload, timeout)

		// 409: an earlier attempt with the same idempotency key is still running.
		retryable := err != nil || status == 409 || status == 429 || status >= 500
		if attempt < attempts && ctx.Err() == nil && retryable {
			wait := c.backoff(attempt)
			if s, convErr := strconv.Atoi(header.Get("Retry-After")); convErr == nil && s >= 0 {
				if s > 30 {
					s = 30
				}
				wait = time.Duration(s) * time.Second
			}
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
				continue
			case <-ctx.Done():
				timer.Stop()
				return &Error{Message: "request was canceled: " + ctx.Err().Error(), Err: ctx.Err()}
			}
		}

		if err != nil {
			switch {
			case ctx.Err() != nil:
				return &Error{Message: "request was canceled: " + ctx.Err().Error(), Err: ctx.Err()}
			case errors.Is(err, context.DeadlineExceeded):
				return &Error{Message: fmt.Sprintf("request timed out after %s", timeout), Err: err}
			default:
				return &Error{Message: "could not reach Mailvoidr: " + err.Error(), Err: err}
			}
		}
		if status < 200 || status > 299 {
			return newAPIError(status, body)
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(body, out); err != nil {
			return &Error{StatusCode: status, Message: "could not read the response: " + err.Error(), Body: body, Err: err}
		}
		return nil
	}
}

func (c *Client) attempt(ctx context.Context, r call, endpoint string, payload []byte, timeout time.Duration) (int, http.Header, []byte, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, endpoint, reader)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "mailvoidr-go/"+Version)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", r.idempotencyKey)
	}

	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, body, err
}

func defaultBackoff(attempt int) time.Duration {
	d := 8 * time.Second
	if attempt < 5 {
		d = 500 * time.Millisecond << (attempt - 1)
	}
	return d + time.Duration(rand.Int63n(int64(250*time.Millisecond)))
}

func newAPIError(status int, body []byte) *Error {
	e := &Error{StatusCode: status, Body: body}
	// Decode each field on its own, so one odd field never hides the others.
	var data map[string]json.RawMessage
	_ = json.Unmarshal(body, &data)
	var message, apiError string
	_ = json.Unmarshal(data["message"], &message)
	_ = json.Unmarshal(data["error"], &apiError)
	if json.Unmarshal(data["errors"], &e.Errors) != nil {
		e.Errors = nil
	}
	if json.Unmarshal(data["results"], &e.Results) != nil {
		e.Results = nil
	}

	switch {
	case status >= 300 && status < 400:
		e.Message = "unexpected redirect: check that the base URL points at the Mailvoidr API"
	case apiError != "":
		e.Message = apiError
	case message != "":
		e.Message = message
	default:
		e.Message = "the request failed"
		fields := make([]string, 0, len(e.Errors))
		for field := range e.Errors {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		for _, field := range fields {
			if len(e.Errors[field]) > 0 {
				e.Message = e.Errors[field][0]
				return e
			}
		}
		if len(e.Results) > 0 && e.Results[0].Error != "" {
			e.Message = e.Results[0].Error
		}
	}
	return e
}
