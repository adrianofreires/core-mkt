// Code generated from modules.yaml by scripts/modules; DO NOT EDIT.

package bootstrap

import (
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	module3 "github.com/adrianofreires/core-mkt/modules/approvals"
	module2 "github.com/adrianofreires/core-mkt/modules/brazil"
	module1 "github.com/adrianofreires/core-mkt/modules/projects"
)

var declared = []modules.Entry{
	{ID: "projects", Version: "0.2.0", Module: module1.New(), Fixed: true},
	{ID: "brazil", Version: "0.2.0", Module: module2.New()},
	{ID: "approvals", Version: "0.2.0", Module: module3.New()},
}
