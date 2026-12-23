package feature_test

import (
	"testing"

	"github.com/adrianofreires/core-mkt/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	client := tests.New(t)

	client.Do(tests.Request(tests.NewAgency(t, client), "/")).AssertOK().AssertInertia("Welcome")
}
