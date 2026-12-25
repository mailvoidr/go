package mailvoidr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// SandboxService reads the email caught by a test key.
type SandboxService struct {
	Messages *SandboxMessagesService
	client   *Client
}

// SandboxInbox is your sandbox inbox with its SMTP credentials.
type SandboxInbox struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	SMTPHost      string `json:"smtp_host"`
	SMTPPort      int    `json:"smtp_port"`
	MessagesCount int    `json:"messages_count"`
	UnreadCount   int    `json:"unread_count"`
	IsActive      bool   `json:"is_active"`
	CreatedAt     string `json:"created_at"`
}

// SandboxStats counts recent sandbox email.
type SandboxStats struct {
	MessagesLast24h int `json:"messages_last_24h"`
}

// SandboxOverview is the sandbox state. Both fields are nil until the sandbox is enabled.
type SandboxOverview struct {
	Inbox *SandboxInbox `json:"inbox"`
	Stats *SandboxStats `json:"stats"`
}

// Get returns your sandbox inbox and its SMTP credentials.
func (s *SandboxService) Get(ctx context.Context) (*SandboxOverview, error) {
	out := new(SandboxOverview)
	if err := s.client.do(ctx, call{method: http.MethodGet, path: "/sandbox"}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Send puts a test email in the sandbox. It is caught, never delivered.
func (s *SandboxService) Send(ctx context.Context, params *SendEmailParams) (*SendEmailResponse, error) {
	out := new(SendEmailResponse)
	if err := s.client.do(ctx, call{method: http.MethodPost, path: "/sandbox/send", body: params}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// SandboxMessagesService reads and clears caught messages.
type SandboxMessagesService struct{ client *Client }

// ListSandboxMessagesParams filters the message list.
type ListSandboxMessagesParams struct {
	Search string
	Unread bool
	Read   bool
	// Cursor is Meta.NextCursor from the previous page.
	Cursor string
}

// SandboxMessageSummary is one row of the message list.
type SandboxMessageSummary struct {
	ID               string   `json:"id"`
	Subject          string   `json:"subject"`
	From             string   `json:"from"`
	To               string   `json:"to"`
	Preview          string   `json:"preview"`
	IsRead           bool     `json:"is_read"`
	AttachmentsCount int      `json:"attachments_count"`
	CreatedAt        string   `json:"created_at"`
	SpamScore        *float64 `json:"spam_score"`
	HTMLSupportScore *float64 `json:"html_support_score"`
}

// PageMeta holds the cursors for a list. NextCursor is empty on the last page.
type PageMeta struct {
	PerPage    int    `json:"per_page"`
	NextCursor string `json:"next_cursor"`
	PrevCursor string `json:"prev_cursor"`
}

// SandboxMessageList is one page of messages.
type SandboxMessageList struct {
	Data []SandboxMessageSummary `json:"data"`
	Meta PageMeta                `json:"meta"`
}

// SandboxAttachment describes an attachment.
type SandboxAttachment struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	ContentType   string `json:"content_type"`
	Size          int64  `json:"size"`
	FormattedSize string `json:"formatted_size"`
}

// SandboxHeader is one email header.
type SandboxHeader struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SandboxAnalysis is the spam and HTML check of a message.
type SandboxAnalysis struct {
	Status           string          `json:"status"`
	SpamScore        *float64        `json:"spam_score"`
	SpamRating       string          `json:"spam_rating"`
	SpamRules        json.RawMessage `json:"spam_rules"`
	HTMLSupportScore *float64        `json:"html_support_score"`
	HTMLIssuesCount  int             `json:"html_issues_count"`
	HTMLChecks       json.RawMessage `json:"html_checks"`
	HTMLIssues       json.RawMessage `json:"html_issues"`
	AnalyzedAt       *string         `json:"analyzed_at"`
}

// SandboxMessage is a caught message with its content.
type SandboxMessage struct {
	ID            string              `json:"id"`
	Subject       string              `json:"subject"`
	From          string              `json:"from"`
	To            string              `json:"to"`
	Cc            string              `json:"cc"`
	Bcc           string              `json:"bcc"`
	HTMLBody      string              `json:"html_body"`
	TextBody      string              `json:"text_body"`
	Size          int64               `json:"size"`
	FormattedSize string              `json:"formatted_size"`
	IsRead        bool                `json:"is_read"`
	CreatedAt     string              `json:"created_at"`
	Attachments   []SandboxAttachment `json:"attachments"`
	Headers       []SandboxHeader     `json:"headers"`
	Analysis      *SandboxAnalysis    `json:"analysis"`
}

// List returns caught messages, newest first. params may be nil.
func (s *SandboxMessagesService) List(ctx context.Context, params *ListSandboxMessagesParams) (*SandboxMessageList, error) {
	query := url.Values{}
	if params != nil {
		if params.Search != "" {
			query.Set("search", params.Search)
		}
		if params.Unread {
			query.Set("unread", "true")
		}
		if params.Read {
			query.Set("read", "true")
		}
		if params.Cursor != "" {
			query.Set("cursor", params.Cursor)
		}
	}
	out := new(SandboxMessageList)
	if err := s.client.do(ctx, call{method: http.MethodGet, path: "/sandbox/messages", query: query}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one message and marks it as read.
func (s *SandboxMessagesService) Get(ctx context.Context, id string) (*SandboxMessage, error) {
	var out struct {
		Message *SandboxMessage `json:"message"`
	}
	if err := s.client.do(ctx, call{method: http.MethodGet, path: "/sandbox/messages/" + url.PathEscape(id)}, &out); err != nil {
		return nil, err
	}
	return out.Message, nil
}

// Raw returns the full MIME source of a message.
func (s *SandboxMessagesService) Raw(ctx context.Context, id string) (string, error) {
	var out struct {
		Raw string `json:"raw"`
	}
	err := s.client.do(ctx, call{method: http.MethodGet, path: "/sandbox/messages/" + url.PathEscape(id) + "/raw"}, &out)
	return out.Raw, err
}

type countResponse struct {
	Count int `json:"count"`
}

// MarkAllRead marks every message as read and returns how many changed.
func (s *SandboxMessagesService) MarkAllRead(ctx context.Context) (int, error) {
	var out countResponse
	err := s.client.do(ctx, call{method: http.MethodPost, path: "/sandbox/messages/mark-all-read"}, &out)
	return out.Count, err
}

// Clear deletes every message in the sandbox and returns how many were deleted.
func (s *SandboxMessagesService) Clear(ctx context.Context) (int, error) {
	var out countResponse
	err := s.client.do(ctx, call{method: http.MethodDelete, path: "/sandbox/messages"}, &out)
	return out.Count, err
}
