// Package jobs holds the work that the queue worker does.
package jobs

import (
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/mails"
)

var All = []any{
	SendAccountWarning{},
	SendApprovalCode{},
	SendInvitation{},
	SendPasswordReset{},
	SendSample{},
	SendSignCode{},
	SendVaultWarning{},
	SendAccessWarning{},
}

// WorkEveryQueue completes the command line of queue:work. Without --queue the framework works only
// the default queue, and the e-mails that people wait for would never leave.
func WorkEveryQueue(args []string) []string {
	if len(args) < 2 || args[1] != "queue:work" || slices.ContainsFunc(args, func(arg string) bool {
		return strings.HasPrefix(strings.TrimLeft(arg, "-"), "queue=") || arg == "--queue" || arg == "-queue"
	}) {
		return args
	}

	return append(slices.Clone(args), "--queue="+mails.SecurityQueue+",default")
}
