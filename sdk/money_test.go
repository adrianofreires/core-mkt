package sdk

import "testing"

func TestAllocatePreservesTotalCents(t *testing.T) {
	parts, err := Allocate(10000, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []int64{3334, 3333, 3333}
	for i := range want {
		if parts[i] != want[i] {
			t.Fatalf("parts[%d] = %d, want %d (full=%v)", i, parts[i], want[i], parts)
		}
	}
}

func TestAllocateNegativeAmount(t *testing.T) {
	parts, err := Allocate(-100, []int64{1, 1, 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var sum int64
	for _, p := range parts {
		sum += p
	}
	if sum != -100 {
		t.Fatalf("sum = %d, want -100 (parts=%v)", sum, parts)
	}
}

func TestProrateHalfUp(t *testing.T) {
	got, err := Prorate(1000, 1, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 333 {
		t.Fatalf("got %d, want 333", got)
	}

	gotHalf, err := Prorate(5, 1, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotHalf != 3 {
		t.Fatalf("got %d, want 3 (half-up)", gotHalf)
	}
}
