package finance

import "testing"

func TestTheBillOfAPurchase(t *testing.T) {
	for _, one := range []struct {
		closes, due      int
		day, month, dues string
	}{
		{25, 5, "2026-03-25", "2026-04-01", "2026-04-05"},
		{25, 5, "2026-03-26", "2026-05-01", "2026-05-05"},
		{5, 12, "2026-03-05", "2026-03-01", "2026-03-12"},
		{5, 12, "2026-03-06", "2026-04-01", "2026-04-12"},
		{25, 5, "2026-12-26", "2027-02-01", "2027-02-05"},
		{31, 10, "2026-02-28", "2026-03-01", "2026-03-10"}, // A month without the day closes on its last one.
		{31, 10, "2026-01-31", "2026-02-01", "2026-02-10"},
		{20, 31, "2026-02-10", "2026-02-01", "2026-02-28"},
	} {
		card := account{Kind: cardKind, ClosesDay: one.closes, DueDay: one.due}
		month := card.billOf(one.day)
		if month != one.month || card.dueIn(month) != one.dues {
			t.Errorf("a purchase of %s, with a card that closes on %d and is due on %d, is in the bill of %s, due on %s", one.day, one.closes, one.due, month, card.dueIn(month))
		}
	}
}
