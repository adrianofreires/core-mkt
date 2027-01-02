// Package messages has the subject and the text of each e-mail, which an agency may write in its own words
// (EM-79). The button, its link, and the explanation below it are never part of the text, so nobody can take the
// link of a new password away.
package messages

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/adrianofreires/core-mkt/internal/core/i18n"
)

// The templates. Their originals are the texts core.mail.<id>_subject and core.mail.<id>_body.
const (
	Reset      = "reset"
	Invitation = "invitation"
	// PortalInvitation is for a contact of a client.
	PortalInvitation = "portal_invitation"
	// ApprovalCode has the code that opens the link of a contact who approves without an account.
	ApprovalCode = "approval_code"
	Assigned     = "assigned"
	Mention      = "mention"
	Morning      = "morning"
	Reminder     = "reminder"
	ReminderFrom = "reminder_from"

	// These go to the contacts of the clients (EM-92). The news joins what the team answered and what changed in the work.
	ClientPieces   = "client_pieces"
	ClientReminder = "client_reminder"
	ClientNews     = "client_news"
	ClientAccess   = "client_access"

	// These are about a document in the portal (EM-113). They have its name, and never an amount.
	ClientDocument = "client_document"
	ClientAmount   = "client_amount"
	ClientEnding   = "client_ending"

	// These have the title of an announcement, and where to read it (EM-95).
	Announcement       = "announcement"
	ClientAnnouncement = "client_announcement"

	// These go to who signs a document by a link (EM-111). The copy has the PDF, and no link.
	SignInvite   = "sign_invite"
	SignReminder = "sign_reminder"
	SignAnswer   = "sign_answer"
	SignTalk     = "sign_talk"
	SignCopy     = "sign_copy"

	// Invoice has the link of the page where a client pays (EM-148).
	Invoice = "invoice"
	// These remind a client of an invoice, before the day when it is due and after it (EM-159).
	InvoiceSoon = "invoice_soon"
	InvoiceLate = "invoice_late"
)

// Most characters of each part, as the person writes it.
const (
	MaxSubject = 150
	MaxBody    = 2000
)

// Text is what an agency writes. It is plain, and an empty line starts another paragraph.
type Text struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// Template is one e-mail.
type Template struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	// Fixed cannot be turned off, because nobody gets in without it.
	Fixed bool `json:"fixed"`
	// Personal goes only to who turned it on for themselves.
	Personal bool `json:"personal"`
	// Coded shows a code where the others have a button.
	Coded bool `json:"coded"`
	// Plain has neither a button nor a code.
	Plain bool `json:"plain"`
	// Fields are what the text may have between braces, by their names in the code. Each language has its own
	// names for them, core.messages.field_<name>.
	Fields []string `json:"-"`
}

// Templates in the order of the screen.
var Templates = []Template{
	{ID: Assigned, Group: "work", Personal: true, Fields: []string{"name", "summary", "agency"}},
	{ID: Mention, Group: "work", Personal: true, Fields: []string{"name", "summary", "agency"}},
	{ID: Morning, Group: "work", Personal: true, Fields: []string{"name", "summary", "agency"}},
	{ID: Announcement, Group: "work", Fields: []string{"name", "summary", "agency"}},
	{ID: Reminder, Group: "reminders", Fields: []string{"name", "text", "agency"}},
	{ID: ReminderFrom, Group: "reminders", Fields: []string{"name", "person", "text", "agency"}},
	{ID: ClientPieces, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientReminder, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientNews, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientAccess, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientAnnouncement, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientDocument, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientAmount, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: ClientEnding, Group: "clients", Fields: []string{"name", "summary", "agency"}},
	{ID: SignInvite, Group: "signing", Fixed: true, Fields: []string{"name", "document", "agency"}},
	{ID: SignReminder, Group: "signing", Fixed: true, Fields: []string{"name", "document", "agency"}},
	{ID: SignAnswer, Group: "signing", Fixed: true, Fields: []string{"name", "document", "agency"}},
	{ID: SignTalk, Group: "signing", Fixed: true, Fields: []string{"name", "document", "agency"}},
	{ID: SignCopy, Group: "signing", Fixed: true, Plain: true, Fields: []string{"name", "document", "agency"}},
	{ID: Invoice, Group: "paying", Fixed: true, Fields: []string{"client", "invoice", "work", "amount", "date", "agency"}},
	{ID: InvoiceSoon, Group: "paying", Fixed: true, Fields: []string{"client", "invoice", "work", "amount", "date", "agency"}},
	{ID: InvoiceLate, Group: "paying", Fixed: true, Fields: []string{"client", "invoice", "work", "amount", "date", "agency"}},
	{ID: Reset, Group: "access", Fixed: true, Fields: []string{"name", "agency"}},
	{ID: Invitation, Group: "access", Fixed: true, Fields: []string{"person", "agency"}},
	{ID: PortalInvitation, Group: "access", Fixed: true, Fields: []string{"name", "client", "agency"}},
	{ID: ApprovalCode, Group: "access", Fixed: true, Coded: true, Fields: []string{"name", "agency"}},
}

// lists reports that the e-mail has a list of what it is about.
func (t Template) lists() bool {
	return (t.Personal || t.Group == "clients") && t.ID != ClientAnnouncement
}

// Find returns a template.
func Find(id string) (Template, bool) {
	at := slices.IndexFunc(Templates, func(t Template) bool { return t.ID == id })
	if at < 0 {
		return Template{}, false
	}

	return Templates[at], true
}

// Word is the name of a field in a language, such as "agência".
func Word(locale, field string) string { return core(locale, "core.messages.field_"+field, nil) }

// core translates a text of the Core. The tests read every one of them, in every language.
func core(locale, key string, values map[string]any) string {
	text, err := i18n.Core().Translate(locale, key, values)
	if err != nil {
		return key
	}

	return text
}

// Original is the text that comes with the system.
func (t Template) Original(locale string) Text {
	values := map[string]any{}
	for _, field := range t.Fields {
		values[field] = "{" + field + "}"
	}

	return Text{core(locale, "core.mail."+t.ID+"_subject", values), core(locale, "core.mail."+t.ID+"_body", values)}
}

// Shown writes the fields of a stored text by their names in a language.
func (t Template) Shown(locale string, text Text) Text {
	names := []string{}
	for _, field := range t.Fields {
		names = append(names, "{"+field+"}", "{"+Word(locale, field)+"}")
	}
	replace := strings.NewReplacer(names...)

	return Text{replace.Replace(text.Subject), replace.Replace(text.Body)}
}

// Refusal is why a text cannot be used. Field is subject or body.
type Refusal struct {
	Field  string
	Key    string
	Values map[string]any
}

// Read checks what somebody wrote in a language, and returns it as the database keeps it. web/ui-kit/testdata/messages.json
// has the cases that the screen refuses too.
func (t Template) Read(locale string, written Text) (Text, *Refusal) {
	fields := map[string]string{}
	for _, field := range t.Fields {
		fields[Word(locale, field)] = field
	}
	subject, refusal := read(strings.Join(strings.Fields(written.Subject), " "), fields, MaxSubject)
	if refusal != nil {
		refusal.Field = "subject"

		return Text{}, refusal
	}
	body, refusal := read(strings.ReplaceAll(written.Body, "\r\n", "\n"), fields, MaxBody)
	if refusal != nil {
		refusal.Field = "body"

		return Text{}, refusal
	}

	return Text{subject, body}, nil
}

var (
	// code is what some program could take for more than a text, although every e-mail escapes it too.
	code  = regexp.MustCompile(`(?i)</?[a-z!][^>]*>?|(java|vb)script:|&(#\w+|[a-z]+);`)
	field = regexp.MustCompile(`\{([^{}]*)\}`)
)

const shownCode = 40

func read(text string, fields map[string]string, most int) (string, *Refusal) {
	text = strings.TrimSpace(norm.NFC.String(strings.ToValidUTF8(text, "")))
	if text == "" {
		return "", &Refusal{Key: "core.messages.empty"}
	}
	if strings.ContainsFunc(text, invisible) {
		return "", &Refusal{Key: "core.messages.invisible"}
	}
	if found := code.FindString(text); found != "" {
		if runes := []rune(found); len(runes) > shownCode {
			found = string(runes[:shownCode])
		}

		return "", &Refusal{Key: "core.messages.code", Values: map[string]any{"code": found}}
	}
	for _, one := range field.FindAllStringSubmatch(text, -1) {
		if fields[one[1]] == "" {
			return "", &Refusal{Key: "core.messages.unknown", Values: map[string]any{"field": one[0]}}
		}
	}
	if strings.ContainsAny(field.ReplaceAllString(text, ""), "{}") {
		return "", &Refusal{Key: "core.messages.brace", Values: map[string]any{"open": "{", "close": "}"}}
	}
	if utf8.RuneCountInString(text) > most {
		return "", &Refusal{Key: "core.messages.long", Values: map[string]any{"max": most}}
	}

	return field.ReplaceAllStringFunc(text, func(one string) string { return "{" + fields[strings.Trim(one, "{}")] + "}" }), nil
}

// invisible reports a character that shows nothing and may hide or turn around what is beside it. The one that
// joins emojis and those that some languages write with stay.
func invisible(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case unicode.IsControl(r):
		return true
	}

	return r == '\u200b' || r == '\u2060' || r == '\ufeff' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' || r >= 0xE0000 && r <= 0xE007F
}

// Write puts the values in a stored text. It reports false for one that is empty or not valid any more, and then
// the original goes: an e-mail never waits for the words of somebody.
func (t Template) Write(own Text, values map[string]any) (Text, bool) {
	fields, pairs := map[string]string{}, []string{}
	for _, one := range t.Fields {
		value, _ := values[one].(string)
		fields[one], pairs = one, append(pairs, "{"+one+"}", value)
	}
	for _, part := range []string{own.Subject, own.Body} {
		// Names in one language may be longer than in the code.
		if _, refusal := read(part, fields, 2*MaxBody); refusal != nil {
			return Text{}, false
		}
	}
	// One pass, so that a name with braces stays a name.
	put := strings.NewReplacer(pairs...)
	text := Text{strings.Join(strings.Fields(put.Replace(own.Subject)), " "), strings.TrimSpace(put.Replace(own.Body))}

	return text, text.Subject != "" && text.Body != ""
}

// Paragraphs splits a text into them, and each one into its lines.
func Paragraphs(body string) (paragraphs [][]string) {
	lines := []string{}
	for _, line := range append(strings.Split(body, "\n"), "") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		} else if len(lines) > 0 {
			paragraphs, lines = append(paragraphs, lines), []string{}
		}
	}

	return paragraphs
}
