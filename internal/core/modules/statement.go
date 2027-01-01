package modules

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/sdk"
)

var codeRe = regexp.MustCompile(`^[A-Z]{3}$`)

const (
	// MaxStatement is how many lines one statement has.
	MaxStatement = 2000

	maxLineText = 300
	maxLineID   = 100
	// maxLineAmount keeps every sum of a statement far from the limits of a BIGINT.
	maxLineAmount = 1_000_000_000_000_00
)

func (r *Resource) checkStatement() error {
	if one := r.Statement; one != nil && (one.Sees == nil || one.Accounts == nil || one.Read == nil || one.Pool == nil || one.Save == nil || one.Past == nil || one.Undo == nil || r.Inside != "") {
		return errors.New("Statement needs all of its functions, and a list that leads to it")
	}

	return nil
}

// Compares reports whether a person may bring what a bank says of these records, as far as their permissions tell. The module
// has the last word, in [sdk.BankStatement.Sees].
func (r *Resource) Compares(p *auth.Principal) bool {
	return r.Statement != nil && r.Allows(p) && p.HasPermission(r.Write)
}

// SaveStatement keeps what a person answered about the lines of a statement.
func (r *Resource) SaveStatement(ctx context.Context, tx sdk.Tx, id string, file sdk.StatementFile, answers map[int]string) ([]sdk.Notice, error) {
	said, err := r.Statement.Save(ctx, tx, id, file, answers)
	if err != nil {
		return nil, err
	}

	return said, tx.(*request).count(ctx, r.Module, len(answers))
}

// CheckStatement checks what the browser read, and shortens its texts. A file that this browser would not send is
// sdk.ErrNotFound.
func CheckStatement(file *sdk.StatementFile) error {
	if !sdk.IsID(file.Account) || len(file.Lines) == 0 || len(file.Lines) > MaxStatement || !isMinor(file.Balance) || file.BalanceOn != "" && !isDay(file.BalanceOn) {
		return sdk.ErrNotFound
	}
	if file.Currency != "" && !codeRe.MatchString(file.Currency) {
		return sdk.ErrNotFound
	}
	if file.Name = short(file.Name, maxFileName); file.Name == "" {
		return sdk.ErrNotFound
	}
	file.Source = short(file.Source, 4)
	for i := range file.Lines {
		line := &file.Lines[i]
		if !isDay(line.Day) || line.Amount == 0 || !isMinor(line.Amount) {
			return sdk.ErrNotFound
		}
		line.Text, line.ID = short(line.Text, maxLineText), short(line.ID, maxLineID)
	}

	return nil
}

func isMinor(amount int64) bool { return amount >= -maxLineAmount && amount <= maxLineAmount }

func isDay(text string) bool {
	day, err := time.Parse(time.DateOnly, text)

	return err == nil && day.Year() >= 1990 && day.Year() < 2100
}

// short keeps the start of a text, in one line.
func short(text string, most int) string {
	text = strings.Join(strings.Fields(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")), " ")
	if utf8.RuneCountInString(text) > most {
		text = strings.TrimSpace(string([]rune(text)[:most]))
	}

	return text
}
