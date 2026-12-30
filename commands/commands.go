package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&BackupCheck{},
	&BackupFetch{},
	&BackupKey{},
	&BackupList{},
	&BackupSend{},
	&BackupWarn{},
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
