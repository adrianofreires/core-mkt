package main

import (
	// The production image has no time zone files, and agencies choose theirs.
	_ "time/tzdata"

	laravel "go.laravel.com"

	"github.com/adrianofreires/core-mkt/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
