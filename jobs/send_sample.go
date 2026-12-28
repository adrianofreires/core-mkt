package jobs

import (
	"context"

	"go.laravel.com/queue"

	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/mails"
)

// SendSample e-mails a template to who writes it, with the text that is on their screen and the data of an example.
type SendSample struct {
	Email    string        `json:"email"`
	Template string        `json:"template"`
	Locale   string        `json:"locale"`
	Name     string        `json:"name"`
	Agency   string        `json:"agency"`
	URL      string        `json:"url"`
	Text     messages.Text `json:"text"`
}

func (SendSample) JobName() string           { return "core.messages.send_sample" }
func (SendSample) JobOptions() queue.Options { return queue.Options{Tries: 2} }

func (j SendSample) Handle(ctx context.Context) error {
	return send(ctx, j.Email, mails.Sample{Template: j.Template, Locale: j.Locale, Name: j.Name, Agency: j.Agency, URL: j.URL, Own: j.Text})
}
