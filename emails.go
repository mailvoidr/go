package mailvoidr

import (
	"context"
	"net/http"
	"net/url"
)

// EmailsService sends email and checks delivery.
type EmailsService struct{ client *Client }

// SendEmailParams describes an email. Set HTML, Text or both, or use TemplateID instead.
type SendEmailParams struct {
	// From is "hello@yourdomain.com" or "Acme <hello@yourdomain.com>".
	From string `json:"from"`
	// FromName wins over a name written inside From.
	FromName string `json:"from_name,omitempty"`
	// To, Cc and Bcc take up to 50 recipients in total.
	To      []string `json:"to"`
	Cc      []string `json:"cc,omitempty"`
	Bcc     []string `json:"bcc,omitempty"`
	ReplyTo string   `json:"reply_to,omitempty"`
	// Subject is required unless you send a template.
	Subject string `json:"subject,omitempty"`
	HTML    string `json:"html,omitempty"`
	Text    string `json:"text,omitempty"`
	// TemplateID sends a saved template.
	TemplateID        string `json:"template_id,omitempty"`
	TemplateVersionID string `json:"template_version_id,omitempty"`
	// Variables fills the template's {{ placeholders }}.
	Variables   map[string]any `json:"variables,omitempty"`
	TrackOpens  bool           `json:"track_opens,omitempty"`
	TrackClicks bool           `json:"track_clicks,omitempty"`
}

// EmailUsage is your plan's email use. Limit and Remaining are nil when unlimited.
type EmailUsage struct {
	Used      int  `json:"used"`
	Limit     *int `json:"limit"`
	Remaining *int `json:"remaining"`
}

// SendEmailResponse is the result of a send.
type SendEmailResponse struct {
	ID        string `json:"id"`
	MessageID string `json:"message_id"`
	// Status is "captured" with a test key, otherwise the live status, e.g. "queued".
	Status string `json:"status"`
	// EmailUsage is set for live keys only.
	EmailUsage *EmailUsage `json:"email_usage"`
}

// EmailRecipient is the delivery state of one recipient.
type EmailRecipient struct {
	Address string `json:"address"`
	// Type is "to", "cc" or "bcc".
	Type        string  `json:"type"`
	Status      string  `json:"status"`
	Attempts    int     `json:"attempts"`
	SMTPCode    *int    `json:"smtp_code"`
	Response    string  `json:"response"`
	DeliveredAt *string `json:"delivered_at"`
	FailedAt    *string `json:"failed_at"`
	BouncedAt   *string `json:"bounced_at"`
}

// Email is a live send and its delivery state.
type Email struct {
	ID         string           `json:"id"`
	MessageID  string           `json:"message_id"`
	Status     string           `json:"status"`
	From       string           `json:"from"`
	To         []string         `json:"to"`
	Subject    string           `json:"subject"`
	Error      string           `json:"error"`
	QueuedAt   *string          `json:"queued_at"`
	SentAt     *string          `json:"sent_at"`
	BouncedAt  *string          `json:"bounced_at"`
	Recipients []EmailRecipient `json:"recipients"`
}

// SendOption changes a single send.
type SendOption func(*call)

// WithIdempotencyKey makes a send safe to repeat: the same key returns the first
// result for 24 hours and doesn't send again.
func WithIdempotencyKey(key string) SendOption {
	return func(r *call) { r.idempotencyKey = key }
}

// Send sends an email. With a test key it is caught in your sandbox and never
// delivered; with a live key it goes to real inboxes.
func (s *EmailsService) Send(ctx context.Context, params *SendEmailParams, opts ...SendOption) (*SendEmailResponse, error) {
	r := call{method: http.MethodPost, path: "/mail/send", body: params}
	for _, opt := range opts {
		opt(&r)
	}
	out := new(SendEmailResponse)
	if err := s.client.do(ctx, r, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns the delivery status of a live send. It needs a live key.
func (s *EmailsService) Get(ctx context.Context, id string) (*Email, error) {
	out := new(Email)
	if err := s.client.do(ctx, call{method: http.MethodGet, path: "/mail/sends/" + url.PathEscape(id)}, out); err != nil {
		return nil, err
	}
	return out, nil
}
