package sdk

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// Money represents an exact monetary value in integer minor units (BIGINT) plus ISO 4217 currency (ADR-02).
type Money struct {
	AmountMinor int64  `json:"amount"`
	Currency    string `json:"currency"`
}

// In returns the amount that a list has in a currency, or 0. Nothing calculates it from another one (EM-109).
func In(all []Money, currency string) int64 {
	for _, one := range all {
		if one.Currency == currency {
			return one.AmountMinor
		}
	}

	return 0
}

// AddUp adds amounts, with one total for each currency and never one of two of them. The currencies in first come in that
// order, and the others after them. A currency whose total is 0 is left out.
func AddUp(all []Money, first ...string) []Money {
	sums := []Money{}
	for _, currency := range first {
		sums = append(sums, Money{Currency: currency})
	}
	known := len(sums)
	for _, one := range all {
		at := slices.IndexFunc(sums, func(sum Money) bool { return sum.Currency == one.Currency })
		if at < 0 {
			at = len(sums)
			sums = append(sums, Money{Currency: one.Currency})
		}
		sums[at].AmountMinor += one.AmountMinor
	}
	slices.SortStableFunc(sums[known:], func(a, b Money) int { return strings.Compare(a.Currency, b.Currency) })

	return slices.DeleteFunc(sums, func(sum Money) bool { return sum.AmountMinor == 0 })
}

// Prorate computes amountMinor * numerator / denominator using deterministic half-up rounding
// via arbitrary-precision rationals (no IEEE-754 floating-point drift, EM-19).
func Prorate(amountMinor, numerator, denominator int64) (int64, error) {
	if denominator == 0 {
		return 0, errors.New("sdk: proration denominator cannot be zero")
	}
	if denominator < 0 {
		numerator = -numerator
		denominator = -denominator
	}

	num := new(big.Int).Mul(big.NewInt(amountMinor), big.NewInt(numerator))
	den := big.NewInt(denominator)

	sign := int64(1)
	if num.Sign() < 0 {
		sign = -1
		num.Neg(num)
	}

	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	// Half-up: if 2*r >= den, increment quotient.
	twiceR := new(big.Int).Lsh(r, 1)
	if twiceR.Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}

	if !q.IsInt64() {
		return 0, errors.New("sdk: prorated amount overflows int64")
	}
	return sign * q.Int64(), nil
}

// Allocate splits totalMinor across positive weights using the largest-remainder method so that
// the sum of parts ALWAYS equals totalMinor exactly (zero lost cents, EM-19).
func Allocate(totalMinor int64, weights []int64) ([]int64, error) {
	if len(weights) == 0 {
		return nil, errors.New("sdk: weights cannot be empty")
	}
	var sumWeights int64
	for i, w := range weights {
		if w < 0 {
			return nil, fmt.Errorf("sdk: weight at index %d cannot be negative", i)
		}
		sumWeights += w
	}
	if sumWeights == 0 {
		return nil, errors.New("sdk: sum of weights must be greater than zero")
	}

	sign := int64(1)
	absTotal := totalMinor
	if absTotal < 0 {
		sign = -1
		absTotal = -absTotal
	}

	den := big.NewInt(sumWeights)
	totalBig := big.NewInt(absTotal)

	parts := make([]int64, len(weights))
	remainders := make([]*big.Int, len(weights))
	var allocated int64

	for i, w := range weights {
		prod := new(big.Int).Mul(totalBig, big.NewInt(w))
		q, r := new(big.Int).QuoRem(prod, den, new(big.Int))
		parts[i] = q.Int64()
		remainders[i] = r
		allocated += parts[i]
	}

	leftover := absTotal - allocated
	// Distribute residual minor units deterministically to entries with largest remainders (tie-break by lowest index).
	used := make([]bool, len(weights))
	for leftover > 0 {
		bestIdx := -1
		for i := range remainders {
			if used[i] {
				continue
			}
			if bestIdx == -1 || remainders[i].Cmp(remainders[bestIdx]) > 0 {
				bestIdx = i
			}
		}
		if bestIdx == -1 {
			break
		}
		parts[bestIdx]++
		used[bestIdx] = true
		leftover--
	}

	if sign < 0 {
		for i := range parts {
			parts[i] = -parts[i]
		}
	}
	return parts, nil
}
