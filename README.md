# Mailvoidr for Go

The official Mailvoidr SDK for Go. It needs Go 1.21+ and has no dependencies.

```bash
go get github.com/mailvoidr/go
```

## Send an email

```go
package main

import (
	"context"
	"fmt"
	"log"

	mailvoidr "github.com/mailvoidr/go"
)

func main() {
	client, err := mailvoidr.New("mailvoidr_live_...") // or "" to read MAILVOIDR_API_KEY
	if err != nil {
		log.Fatal(err)
	}

	email, err := client.Emails.Send(context.Background(), &mailvoidr.SendEmailParams{
		From:    "Acme <hello@yourdomain.com>",
		To:      []string{"jane@example.com"},
		Subject: "Welcome to Acme",
		HTML:    "<p>Thanks for signing up!</p>",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(email.ID, email.Status) // "queued"
}
```

The `From` domain must be verified in your workspace. To send a saved template, set `TemplateID` and `Variables` instead of `HTML` and `Text`.

### Attachments

```go
pdf, err := os.ReadFile("invoice.pdf")
if err != nil {
	log.Fatal(err)
}

client.Emails.Send(ctx, &mailvoidr.SendEmailParams{
	From:        "hello@yourdomain.com",
	To:          []string{"jane@example.com"},
	Subject:     "Your invoice",
	HTML:        "<p>Your invoice is attached.</p>",
	Attachments: []mailvoidr.Attachment{{Filename: "invoice.pdf", Content: pdf}},
})
```

Files can be up to 10 MB in total per email, or per batch. To show a picture inside the HTML, give it a `ContentID` and use it as the image source: `<img src="cid:logo">`.

### Headers

Add headers of your own, such as `List-Unsubscribe`, or `References` and `In-Reply-To` to keep a reply in its thread:

```go
client.Emails.Send(ctx, &mailvoidr.SendEmailParams{
	From:    "hello@yourdomain.com",
	To:      []string{"jane@example.com"},
	Subject: "Our news",
	HTML:    "<p>Hello</p>",
	Headers: map[string]string{"List-Unsubscribe": "<https://yourdomain.com/unsubscribe/42>"},
})
```

Up to 50 per email. Headers Mailvoidr sets itself, such as `From`, `Subject` and `Message-ID`, are refused.

### Check delivery

```go
status, err := client.Emails.Get(ctx, email.ID)
fmt.Println(status.Status, status.Recipients)
```

### Avoid double sends

With an idempotency key, a retry returns the first result and doesn't send again:

```go
client.Emails.Send(ctx, params, mailvoidr.WithIdempotencyKey("welcome-"+userID))
```

### Send many emails at once

`SendBatch` sends up to 100 separate emails in one request. Each email is checked on its own, so one bad email doesn't stop the rest:

```go
batch, err := client.Emails.SendBatch(ctx, []*mailvoidr.SendEmailParams{
	{From: "hello@yourdomain.com", To: []string{"jane@example.com"}, Subject: "Hi Jane", Text: "Hello"},
	{From: "hello@yourdomain.com", To: []string{"sam@example.com"}, Subject: "Hi Sam", Text: "Hello"},
}, mailvoidr.WithIdempotencyKey("welcome-batch-1")) // the key is optional
if err != nil {
	log.Fatal(err)
}

for _, result := range batch.Results {
	if result.Success {
		fmt.Println(result.Index, result.ID)
	} else {
		fmt.Println(result.Index, result.Error)
	}
}
```

Results come back in the order you sent the emails. If no email was accepted, you get an error with the results in `apiErr.Results`.

A timeout or a lost connection also returns an error, and then some emails may already be on their way. Use an idempotency key, and send the same batch again with the same key: emails that went out are not sent twice.

## Test in the sandbox

Use a test key (`mailvoidr_test_...`). Every email is caught in your sandbox and never reaches a real inbox:

```go
list, err := client.Sandbox.Messages.List(ctx, &mailvoidr.ListSandboxMessagesParams{Search: "Welcome"})
message, err := client.Sandbox.Messages.Get(ctx, list.Data[0].ID) // message.HTMLBody, message.Analysis
source, err := client.Sandbox.Messages.Raw(ctx, list.Data[0].ID)
```

`MarkAllRead` marks every message as read and `Clear` deletes them all.

## Audiences and campaigns

These need a live key with the right scopes.

```go
audience, err := client.Audiences.Create(ctx, &mailvoidr.CreateAudienceParams{Name: "Newsletter"})

subscriber, err := client.Audiences.AddSubscriber(ctx, audience.ID, &mailvoidr.AddSubscriberParams{
	Email:     "jane@example.com",
	FirstName: "Jane",
	Tags:      []string{"beta"},
})

// Saved as a draft. You send it from the Mailvoidr dashboard.
campaign, err := client.Campaigns.Create(ctx, &mailvoidr.CreateCampaignParams{
	Name:       "March update",
	AudienceID: audience.ID,
	From:       "news@yourdomain.com",
	Subject:    "What we shipped in March",
	HTML:       "<p>...</p>",
})
```

## Errors

```go
var apiErr *mailvoidr.Error
if errors.As(err, &apiErr) {
	fmt.Println(apiErr.StatusCode) // 401, 402 (plan limit), 403, 422, 429 ... 0 if there was no response
	fmt.Println(apiErr.Message)    // a plain explanation from the API
	fmt.Println(apiErr.Errors)     // map[from:[The from field must be a valid email address.]]
}
```

## Options

```go
client, err := mailvoidr.New(key,
	mailvoidr.WithTimeout(10*time.Second), // per attempt, default 30s (120s for SendBatch)
	mailvoidr.WithMaxRetries(3),           // for network errors, 429 and 5xx, default 2
	mailvoidr.WithHTTPClient(myClient),
	mailvoidr.WithBaseURL("https://api.mailvoidr.com/api/v1"),
)
```

Only reads and sends with an idempotency key are retried, so an email is never sent twice by accident.
