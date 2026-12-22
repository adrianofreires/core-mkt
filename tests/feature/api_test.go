package feature_test

import (
	"testing"

	laravel "go.laravel.com"

	"github.com/adrianofreires/core-mkt/tests"
)

func TestTheAPIReportsLaravelsVersion(t *testing.T) {
	client := tests.New(t)

	client.GetJSON("/api/version").AssertOK().AssertJSON(map[string]string{"laravel": laravel.Version})
}
