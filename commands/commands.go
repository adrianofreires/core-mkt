package commands

import laravel "go.laravel.com"

var All = []laravel.Command{
	&CreateAgency{},
	&Migrate{},
	&SetPassword{},
	&TestMail{},
}
