package main

import (
	laravel "go.laravel.com"

	"github.com/adrianofreires/core-mkt/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
