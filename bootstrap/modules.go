package bootstrap

//go:generate go run ../scripts/modules ../modules.yaml modules_gen.go

import (
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
)

// Modules returns those that modules.yaml compiles into the application.
func Modules() []modules.Entry { return slices.Clone(declared) }
