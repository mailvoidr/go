package mailvoidr

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// Fields holds a subscriber's custom fields.
type Fields map[string]any

// UnmarshalJSON accepts [] as well, which the API returns when there are no fields.
func (f *Fields) UnmarshalJSON(b []byte) error {
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		*f = Fields{}
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*f = m
	return nil
}

// AudiencesService manages newsletter audiences. It needs a live key with the audiences scope.
type AudiencesService struct{ client *Client }

// CreateAudienceParams describes a new audience.
type CreateAudienceParams struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// DoubleOptIn is on by default. Use Bool(false) to turn it off.
	DoubleOptIn *bool  `json:"double_opt_in,omitempty"`
	FromName    string `json:"from_name,omitempty"`
	FromEmail   string `json:"from_email,omitempty"`
}

// Audience is a list of subscribers.
type Audience struct {
	ID                string   `json:"id"`
	WorkspaceID       string   `json:"workspace_id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	PublicSlug        string   `json:"public_slug"`
	DoubleOptIn       bool     `json:"double_opt_in"`
	FromName          string   `json:"from_name"`
	FromEmail         string   `json:"from_email"`
	PendingCount      int      `json:"pending_count"`
	SubscribedCount   int      `json:"subscribed_count"`
	UnsubscribedCount int      `json:"unsubscribed_count"`
	BouncedCount      int      `json:"bounced_count"`
	ComplainedCount   int      `json:"complained_count"`
	ConfirmationRate  *float64 `json:"confirmation_rate"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
}

// AddSubscriberParams describes a person to add to an audience.
type AddSubscriberParams struct {
	Email     string   `json:"email"`
	FirstName string   `json:"first_name,omitempty"`
	LastName  string   `json:"last_name,omitempty"`
	Fields    Fields   `json:"fields,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	// ConsentAttested skips the confirmation email. Only set it when you already have the person's consent.
	ConsentAttested bool   `json:"consent_attested,omitempty"`
	ConsentText     string `json:"consent_text,omitempty"`
}

// Subscriber is a person in an audience.
type Subscriber struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Email       string `json:"email"`
	// Status is "pending" until a double opt-in is confirmed, then "subscribed".
	Status         string   `json:"status"`
	FirstName      string   `json:"first_name"`
	LastName       string   `json:"last_name"`
	Fields         Fields   `json:"fields"`
	Source         string   `json:"source"`
	Tags           []string `json:"tags"`
	ConfirmedAt    *string  `json:"confirmed_at"`
	SubscribedAt   *string  `json:"subscribed_at"`
	UnsubscribedAt *string  `json:"unsubscribed_at"`
	CreatedAt      string   `json:"created_at"`
}

// Create makes a new audience.
func (s *AudiencesService) Create(ctx context.Context, params *CreateAudienceParams) (*Audience, error) {
	var out struct {
		Audience *Audience `json:"audience"`
	}
	if err := s.client.do(ctx, call{method: http.MethodPost, path: "/mail/audiences", body: params}, &out); err != nil {
		return nil, err
	}
	return out.Audience, nil
}

// AddSubscriber adds someone to an audience. With double opt-in they get a
// confirmation email and stay "pending" until they confirm.
func (s *AudiencesService) AddSubscriber(ctx context.Context, audienceID string, params *AddSubscriberParams) (*Subscriber, error) {
	var out struct {
		Subscriber *Subscriber `json:"subscriber"`
	}
	path := "/mail/audiences/" + url.PathEscape(audienceID) + "/subscribers"
	if err := s.client.do(ctx, call{method: http.MethodPost, path: path, body: params}, &out); err != nil {
		return nil, err
	}
	return out.Subscriber, nil
}

// CampaignsService creates campaigns. It needs a live key with the campaigns scope.
type CampaignsService struct{ client *Client }

// CreateCampaignParams describes a draft campaign. Without AudienceID only Name is saved.
type CreateCampaignParams struct {
	Name       string `json:"name"`
	AudienceID string `json:"audience_id,omitempty"`
	// From is a plain address. Required when AudienceID is set.
	From        string         `json:"from,omitempty"`
	FromName    string         `json:"from_name,omitempty"`
	ReplyTo     string         `json:"reply_to,omitempty"`
	Subject     string         `json:"subject,omitempty"`
	PreviewText string         `json:"preview_text,omitempty"`
	HTML        string         `json:"html,omitempty"`
	Text        string         `json:"text,omitempty"`
	TemplateID  string         `json:"template_id,omitempty"`
	Variables   map[string]any `json:"variables,omitempty"`
	Timezone    string         `json:"timezone,omitempty"`
	TargetsUS   bool           `json:"targets_us,omitempty"`
	ABEnabled   bool           `json:"ab_enabled,omitempty"`
	ABSubjectA  string         `json:"ab_subject_a,omitempty"`
	ABSubjectB  string         `json:"ab_subject_b,omitempty"`
	// ABTestShare is a percentage from 1 to 100.
	ABTestShare   *int `json:"ab_test_share,omitempty"`
	ABWaitMinutes *int `json:"ab_wait_minutes,omitempty"`
}

// Campaign is a newsletter campaign.
type Campaign struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	AudienceID  string `json:"audience_id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Subject     string `json:"subject"`
	PreviewText string `json:"preview_text"`
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
	ReplyTo     string `json:"reply_to"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Create saves a draft campaign. You send it from the Mailvoidr dashboard.
func (s *CampaignsService) Create(ctx context.Context, params *CreateCampaignParams) (*Campaign, error) {
	var out struct {
		Campaign *Campaign `json:"campaign"`
	}
	if err := s.client.do(ctx, call{method: http.MethodPost, path: "/mail/campaigns", body: params}, &out); err != nil {
		return nil, err
	}
	return out.Campaign, nil
}
