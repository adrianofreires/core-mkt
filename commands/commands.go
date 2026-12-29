package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&CreateAgency{},
	&FilesCheck{},
	&Migrate{},
	&ResetTwoFactor{},
	&SetPassword{},
	&StorageCheck{},
	&TestMail{},
	&VaultCheck{},
	&VaultKey{},
}
