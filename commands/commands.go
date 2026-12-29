package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&CreateAgency{},
	&FilesCheck{},
	&Migrate{},
	&PortalDomain{},
	&ResetTwoFactor{},
	&SetPassword{},
	&StorageCheck{},
	&TestMail{},
	&VaultCheck{},
	&VaultKey{},
	&VaultRotate{},
}
