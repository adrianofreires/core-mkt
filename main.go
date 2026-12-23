package main

import (
	"os"

	// The production image has no time zone files, and agencies choose theirs.
	_ "time/tzdata"

	laravel "go.laravel.com"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/jobs"
)

func main() {
	os.Args = jobs.WorkEveryQueue(os.Args)
	laravel.Run(bootstrap.Options())
}
