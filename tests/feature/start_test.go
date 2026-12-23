package feature_test

import (
	"testing"

	"github.com/adrianofreires/core-mkt/tests"
)

func TestTheStartPageRenders(t *testing.T) {
	client := tests.New(t)

	client.Do(tests.Request(tests.NewAgency(t, client), "/")).AssertOK().AssertInertia("Start")
}
