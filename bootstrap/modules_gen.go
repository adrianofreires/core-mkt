// Code generated from modules.yaml by scripts/modules; DO NOT EDIT.

package bootstrap

import (
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	module3 "github.com/adrianofreires/core-mkt/modules/approvals"
	module6 "github.com/adrianofreires/core-mkt/modules/asaas"
	module2 "github.com/adrianofreires/core-mkt/modules/brazil"
	module4 "github.com/adrianofreires/core-mkt/modules/contracts"
	module5 "github.com/adrianofreires/core-mkt/modules/finance"
	module1 "github.com/adrianofreires/core-mkt/modules/projects"
	module7 "github.com/adrianofreires/core-mkt/modules/stripe"
)

var declared = []modules.Entry{
	{ID: "projects", Version: "0.2.0", Module: module1.New(), Fixed: true},
	{ID: "brazil", Version: "0.2.0", Module: module2.New()},
	{ID: "approvals", Version: "0.2.0", Module: module3.New()},
	{ID: "contracts", Version: "0.1.0", Module: module4.New(), Fixed: true},
	{ID: "finance", Version: "0.1.0", Module: module5.New()},
	{ID: "asaas", Version: "0.1.0", Module: module6.New(), Fixed: true},
	{ID: "stripe", Version: "0.1.0", Module: module7.New(), Fixed: true},
}
