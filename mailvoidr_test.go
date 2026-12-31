package mailvoidr

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type reply struct {
	status int
	body   string
	header map[string]string
	delay  time.Duration
}

type recorded struct {
	method, uri string
	header      http.Header
	body        map[string]any
}

func setup(t *testing.T, replies ...reply) (*Client, *[]recorded) {
	t.Helper()
	calls := &[]recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rec := recorded{method: r.Method, uri: r.URL.RequestURI(), header: r.Header}
		_ = json.Unmarshal(raw, &rec.body)
		n := len(*calls)
		*calls = append(*calls, rec)
		if n >= len(replies) {
			t.Errorf("unexpected request %d: %s %s", n+1, r.Method, r.URL)
			return
		}
		time.Sleep(replies[n].delay)
		for k, v := range replies[n].header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(replies[n].status)
		_, _ = io.WriteString(w, replies[n].body)
	}))
	t.Cleanup(srv.Close)
	c, err := New("mailvoidr_live_abc", WithBaseURL(srv.URL+"/api/v1/"))
	if err != nil {
		t.Fatal(err)
	}
	c.backoff = func(int) time.Duration { return 0 }
	return c, calls
}

var msg = &SendEmailParams{From: "Acme <a@b.com>", To: []string{"c@d.com"}, Subject: "s", Text: "t"}
var ctx = context.Background()

func TestSend(t *testing.T) {
	c, calls := setup(t, reply{status: 202, body: `{"success":true,"id":"e1","message_id":null,"status":"queued","email_usage":{"used":3,"limit":null,"remaining":null}}`})
	res, err := c.Emails.Send(ctx, msg, WithIdempotencyKey("order-1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.ID != "e1" || res.Status != "queued" || res.EmailUsage.Used != 3 || res.EmailUsage.Limit != nil {
		t.Fatalf("bad response: %+v", res)
	}
	got := (*calls)[0]
	if got.method != "POST" || got.uri != "/api/v1/mail/send" {
		t.Fatalf("bad request: %s %s", got.method, got.uri)
	}
	for k, want := range map[string]string{
		"Authorization": "Bearer mailvoidr_live_abc", "Accept": "application/json",
		"Content-Type": "application/json", "Idempotency-Key": "order-1", "User-Agent": "mailvoidr-go/" + Version,
	} {
		if got.header.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, got.header.Get(k), want)
		}
	}
	if len(got.body) != 4 || got.body["from"] != "Acme <a@b.com>" {
		t.Errorf("empty fields must be left out: %v", got.body)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"error field", `{"success":false,"error":"You have reached your plan limit."}`, "You have reached your plan limit.", 402},
		{"message field", `{"message":"Bad from.","errors":{"from":["Bad from."]}}`, "Bad from.", 422},
		{"field error only", `{"errors":{"from":["Bad from."]}}`, "Bad from.", 422},
		{"odd errors field", `{"error":"Nope","errors":[]}`, "Nope", 422},
		{"not json", `<html>`, "the request failed", 500},
		{"redirect", ``, "unexpected redirect: check that the base URL points at the Mailvoidr API", 302},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, calls := setup(t, reply{status: tc.status, body: tc.body, header: map[string]string{"Location": "/elsewhere"}})
			_, err := c.Emails.Send(ctx, msg)
			var e *Error
			if !errors.As(err, &e) || e.StatusCode != tc.status || e.Message != tc.want {
				t.Fatalf("got %#v", err)
			}
			if len(*calls) != 1 {
				t.Fatalf("a send without a key must never be retried, got %d calls", len(*calls))
			}
		})
	}
}

func TestRetries(t *testing.T) {
	c, calls := setup(t, reply{status: 429, header: map[string]string{"Retry-After": "0"}}, reply{status: 503}, reply{status: 202, body: `{"id":"x"}`})
	if res, err := c.Emails.Send(ctx, msg, WithIdempotencyKey("k")); err != nil || res.ID != "x" {
		t.Fatal(res, err)
	}
	if len(*calls) != 3 {
		t.Fatalf("got %d calls", len(*calls))
	}
	c, calls = setup(t, reply{status: 500}, reply{status: 200, body: `{"id":"e/1","status":"sent","subject":null,"to":["a@b.com"]}`})
	if e, err := c.Emails.Get(ctx, "e/1"); err != nil || e.Status != "sent" {
		t.Fatal(e, err)
	}
	if (*calls)[1].uri != "/api/v1/mail/sends/e%2F1" {
		t.Fatal((*calls)[1].uri)
	}
	c, _ = setup(t, reply{status: 500}, reply{status: 500}, reply{status: 500})
	if _, err := c.Emails.Get(ctx, "e1"); err == nil {
		t.Fatal("expected an error once retries run out")
	}
}

func TestSendBatch(t *testing.T) {
	c, calls := setup(t,
		reply{status: 409},
		reply{status: 202, body: `{"success":false,"accepted":1,"rejected":1,"results":[
			{"index":0,"success":true,"id":"e1","message_id":null,"status":"queued"},
			{"index":1,"success":false,"status_code":422,"error":"Bad from.","errors":{"from":["Bad from."]}}],
			"email_usage":{"used":3,"limit":null,"remaining":null}}`},
	)
	res, err := c.Emails.SendBatch(ctx, []*SendEmailParams{msg, {From: "bad", To: []string{"c@d.com"}}}, WithIdempotencyKey("b1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Success || res.Accepted != 1 || res.Rejected != 1 || res.EmailUsage.Used != 3 || res.Results[0].ID != "e1" {
		t.Fatalf("bad response: %+v", res)
	}
	if r := res.Results[1]; r.Index != 1 || r.Success || r.StatusCode != 422 || r.Error != "Bad from." || r.Errors["from"][0] != "Bad from." {
		t.Fatalf("bad result: %+v", r)
	}
	got := (*calls)[1]
	if got.uri != "/api/v1/mail/send/batch" || got.header.Get("Idempotency-Key") != "b1" {
		t.Fatalf("bad request: %+v", got)
	}
	if emails := got.body["emails"].([]any); len(emails) != 2 || emails[1].(map[string]any)["from"] != "bad" {
		t.Fatalf("bad body: %v", got.body)
	}
}

func TestRefusedBatch(t *testing.T) {
	c, _ := setup(t, reply{status: 402, body: `{"success":false,"accepted":0,"rejected":1,"results":[{"index":0,"success":false,"status_code":402,"error":"Plan limit reached."}]}`})
	_, err := c.Emails.SendBatch(ctx, []*SendEmailParams{msg})
	var e *Error
	if !errors.As(err, &e) || e.StatusCode != 402 || e.Message != "Plan limit reached." || len(e.Results) != 1 || e.Results[0].StatusCode != 402 {
		t.Fatalf("got %#v", err)
	}

	c, calls := setup(t, reply{status: 503})
	if _, err := c.Emails.SendBatch(ctx, []*SendEmailParams{msg}, WithIdempotencyKey(" ")); err == nil || len(*calls) != 1 {
		t.Fatalf("a batch without a key must never be retried: %v, %d calls", err, len(*calls))
	}
}

func TestBatchTimeout(t *testing.T) {
	c, _ := New("k")
	if c.timeout != 30*time.Second || c.batchTimeout != 120*time.Second {
		t.Fatal(c.timeout, c.batchTimeout)
	}
	c, _ = New("k", WithTimeout(time.Second))
	if c.timeout != time.Second || c.batchTimeout != time.Second {
		t.Fatal(c.timeout, c.batchTimeout)
	}
	c, _ = setup(t, reply{status: 200, delay: 200 * time.Millisecond})
	c.batchTimeout = 20 * time.Millisecond
	if _, err := c.Emails.SendBatch(ctx, []*SendEmailParams{msg}); err == nil || !strings.Contains(err.Error(), "timed out after 20ms") {
		t.Fatal(err)
	}
}

func TestTimeoutAndCancel(t *testing.T) {
	c, _ := setup(t, reply{status: 200, delay: 200 * time.Millisecond})
	c.timeout = 20 * time.Millisecond
	_, err := c.Emails.Send(ctx, msg)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatal(err)
	}
	c, _ = setup(t)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.Emails.Get(canceled, "e1"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestNewsletter(t *testing.T) {
	c, calls := setup(t,
		reply{status: 201, body: `{"audience":{"id":"a1","description":null,"confirmation_rate":null}}`},
		reply{status: 201, body: `{"subscriber":{"id":"s1","status":"pending","fields":[],"tags":["beta"]}}`},
		reply{status: 201, body: `{"subscriber":{"id":"s2","fields":{"plan":"pro"}}}`},
		reply{status: 201, body: `{"campaign":{"id":"c1","audience_id":null}}`},
	)
	a, err := c.Audiences.Create(ctx, &CreateAudienceParams{Name: "News", DoubleOptIn: Bool(false)})
	if err != nil || a.ID != "a1" || (*calls)[0].body["double_opt_in"] != false {
		t.Fatal(a, err, (*calls)[0].body)
	}
	s, err := c.Audiences.AddSubscriber(ctx, "a1", &AddSubscriberParams{Email: "j@x.com"})
	if err != nil || s.Status != "pending" || len(s.Fields) != 0 || (*calls)[1].uri != "/api/v1/mail/audiences/a1/subscribers" {
		t.Fatal(s, err)
	}
	s, err = c.Audiences.AddSubscriber(ctx, "a1", &AddSubscriberParams{Email: "j@x.com"})
	if err != nil || s.Fields["plan"] != "pro" {
		t.Fatal(s, err)
	}
	if p, err := c.Campaigns.Create(ctx, &CreateCampaignParams{Name: "Launch"}); err != nil || p.ID != "c1" {
		t.Fatal(p, err)
	}
}

func TestSandbox(t *testing.T) {
	c, calls := setup(t,
		reply{status: 200, body: `{"inbox":{"id":"i1","smtp_port":587},"stats":{"messages_last_24h":4}}`},
		reply{status: 202, body: `{"id":"m1","status":"captured"}`},
		reply{status: 200, body: `{"data":[{"id":"m1","spam_score":0}],"meta":{"per_page":30,"next_cursor":null,"prev_cursor":null}}`},
		reply{status: 200, body: `{"message":{"id":"m1","html_body":"<p>x</p>","cc":null,"analysis":null}}`},
		reply{status: 200, body: `{"raw":"From: a@b.com\r\n\r\nhello"}`},
		reply{status: 200, body: `{"success":true,"count":2}`},
		reply{status: 200, body: `{"success":true,"count":3}`},
	)
	if o, err := c.Sandbox.Get(ctx); err != nil || o.Inbox.SMTPPort != 587 {
		t.Fatal(o, err)
	}
	if r, err := c.Sandbox.Send(ctx, msg); err != nil || r.Status != "captured" {
		t.Fatal(r, err)
	}
	list, err := c.Sandbox.Messages.List(ctx, &ListSandboxMessagesParams{Search: "hi you", Unread: true})
	if err != nil || list.Data[0].ID != "m1" || (*calls)[2].uri != "/api/v1/sandbox/messages?search=hi+you&unread=true" {
		t.Fatal(list, err, (*calls)[2].uri)
	}
	if m, err := c.Sandbox.Messages.Get(ctx, "m1"); err != nil || m.HTMLBody != "<p>x</p>" {
		t.Fatal(m, err)
	}
	if raw, err := c.Sandbox.Messages.Raw(ctx, "m1"); err != nil || raw != "From: a@b.com\r\n\r\nhello" {
		t.Fatal(raw, err)
	}
	if n, err := c.Sandbox.Messages.MarkAllRead(ctx); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if n, err := c.Sandbox.Messages.Clear(ctx); err != nil || n != 3 || (*calls)[6].method != "DELETE" {
		t.Fatal(n, err)
	}
}

func TestAPIKey(t *testing.T) {
	t.Setenv("MAILVOIDR_API_KEY", "")
	if _, err := New(""); err == nil {
		t.Fatal("expected a missing key error")
	}
	t.Setenv("MAILVOIDR_API_KEY", "from_env")
	if c, err := New(""); err != nil || c.apiKey != "from_env" {
		t.Fatal(err)
	}
}

func TestAttachments(t *testing.T) {
	c, calls := setup(t, reply{status: 202, body: `{"id":"e1"}`}, reply{status: 202, body: `{"id":"e2"}`})
	params := *msg
	params.Attachments = []Attachment{{Filename: "a.pdf", Content: []byte{0, 255}}, {Filename: "b.png", Content: []byte("hi"), ContentID: "logo"}}
	for _, p := range []*SendEmailParams{&params, msg} {
		if _, err := c.Emails.Send(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := json.Marshal((*calls)[0].body["attachments"])
	if string(got) != `[{"content":"AP8=","filename":"a.pdf"},{"content":"aGk=","content_id":"logo","filename":"b.png"}]` {
		t.Fatalf("bad attachments: %s", got)
	}
	if _, ok := (*calls)[1].body["attachments"]; ok {
		t.Fatal("attachments sent for an email without any")
	}
}

func TestHeaders(t *testing.T) {
	c, calls := setup(t, reply{status: 202, body: `{"id":"e1"}`}, reply{status: 202, body: `{"id":"e2"}`})
	params := *msg
	params.Headers = map[string]string{"References": "<1@b.com>"}
	for _, p := range []*SendEmailParams{&params, msg} {
		if _, err := c.Emails.Send(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := (*calls)[0].body["headers"].(map[string]any)
	if len(got) != 1 || got["References"] != "<1@b.com>" {
		t.Fatalf("bad headers: %v", got)
	}
	if _, ok := (*calls)[1].body["headers"]; ok {
		t.Fatal("headers sent for an email without any")
	}
}
