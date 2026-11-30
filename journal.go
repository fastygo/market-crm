package crm

import (
	"context"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// MailEvent is one email as the host sends it (no body).
type MailEvent struct {
	To, Topic, Subject string
	RefType, RefID     string // e.g. "order", "freeze", "user"
	Channel, Provider  string // channel defaults to "email"
	IdempotencyKey     string
}

// MailResult is what the sender answered.
type MailResult struct {
	MessageID, Response string
	Err                 error
}

// Journal writes mail_events. It never blocks a send: errors are logged
// and the zero id is returned.
type Journal struct {
	App core.App
	Now func() time.Time
}

func (j Journal) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Queued records an email about to be sent and returns its event id.
func (j Journal) Queued(ctx context.Context, e MailEvent) string {
	col, err := j.App.FindCachedCollectionByNameOrId("mail_events")
	if err != nil {
		j.App.Logger().Warn("crm: mail journal", "err", err)
		return ""
	}
	if e.Channel == "" {
		e.Channel = "email"
	}
	r := core.NewRecord(col)
	r.Load(map[string]any{"to": cut(strings.ToLower(e.To), 320), "topic": cut(e.Topic, 60), "subject": cut(e.Subject, 300),
		"ref_type": cut(e.RefType, 40), "ref_id": cut(e.RefID, 40), "channel": cut(e.Channel, 20), "provider": cut(e.Provider, 40),
		"status": StatusQueued, "idempotency_key": cut(e.IdempotencyKey, 200)})
	if err := j.App.SaveNoValidateWithContext(ctx, r); err != nil {
		j.App.Logger().Warn("crm: mail journal", "err", err)
		return ""
	}
	return r.Id
}

// Done records the result of a send queued under id.
func (j Journal) Done(ctx context.Context, id string, res MailResult) {
	if id == "" {
		return
	}
	r, err := j.App.FindRecordById("mail_events", id)
	if err != nil {
		j.App.Logger().Warn("crm: mail journal", "err", err)
		return
	}
	r.Set("message_id", cut(res.MessageID, 300))
	if res.Err != nil {
		r.Set("status", StatusFailed)
		r.Set("response", cut(res.Err.Error(), 1000))
	} else {
		r.Set("status", StatusSent)
		r.Set("response", cut(res.Response, 1000))
		r.Set("sent_at", j.now().UTC())
	}
	if err := j.App.SaveNoValidateWithContext(ctx, r); err != nil {
		j.App.Logger().Warn("crm: mail journal", "err", err)
	}
}
