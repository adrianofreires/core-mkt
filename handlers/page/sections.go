package page

import (
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The pages of the settings. Those that existed before keep their addresses, which people saved.
const (
	SettingsPath = "/app/settings"
	AgencyPath   = SettingsPath + "/agency"
	// CompaniesPath has the companies with which the agency signs contracts, and below it the page of each one.
	CompaniesPath = SettingsPath + "/companies"
	// PaymentsPath has the services that receive money on the internet.
	PaymentsPath = SettingsPath + "/payments"
	// InvoicesPath has what the system does on its own with the invoices.
	InvoicesPath = SettingsPath + "/invoices"
	// ServicesPath has what the agency sells.
	ServicesPath = SettingsPath + "/services"
	BrandPath    = SettingsPath + "/brand"
	// PapersPath has the letterhead of the documents.
	PapersPath = SettingsPath + "/papers"
	TagsPath   = SettingsPath + "/tags"
	// SigningPath has how people sign documents, and CodesPath where somebody without an account types a code.
	SigningPath  = SettingsPath + "/signing"
	CodesPath    = SettingsPath + "/codes"
	HolidaysPath = SettingsPath + "/holidays"
	// FieldsPath has the custom fields of every kind of record.
	FieldsPath = SettingsPath + "/fields"
	// AutomationsPath has the rules of the agency, and below it the page of each one.
	AutomationsPath = SettingsPath + "/automations"
	// MessagesPath has the e-mails of the agency, and below it the page of each one.
	MessagesPath = SettingsPath + "/messages"
	// ClientGroupsPath has the groups of clients, and ClientsPath what a new client needs.
	ClientGroupsPath = SettingsPath + "/client-groups"
	ClientsPath      = SettingsPath + "/clients"
	// AccessesPath has who saw each password of the clients.
	AccessesPath = SettingsPath + "/accesses"
	// PortalPath has what the clients see in their portal.
	PortalPath = SettingsPath + "/portal"
	// FilesPath has what the team may send.
	FilesPath   = SettingsPath + "/files"
	RolesPath   = "/app/roles"
	ModulesPath = "/app/modules"
)

// Section is a page of the settings that a person may open.
type Section struct {
	Path string `json:"path"`
	// Label and About are keys of texts.
	Label string   `json:"label"`
	About string   `json:"about"`
	Icon  sdk.Icon `json:"icon"`
	// Group is the key of the title above it.
	Group string `json:"group"`
	// Module is the one that brings it, or empty.
	Module string `json:"module"`
}

// Sections lists the settings that a person may change: those of the Core, and those of each module that the
// agency uses, under its name. Each page checks the permission again.
func Sections(registry *modules.Registry, p *auth.Principal) []Section {
	const agency, people, clients = "core.settings.group_agency", "core.settings.group_people", "core.settings.group_clients"
	all := []Section{}
	add := func(allowed bool, path, name string, icon sdk.Icon, group string) {
		if allowed {
			all = append(all, Section{path, "core.settings." + name, "core.settings." + name + "_about", icon, group, ""})
		}
	}
	add(p.CanManageAgency(), AgencyPath, "agency", "building", agency)
	add(p.CanManageAgency(), CompaniesPath, "companies", "briefcase", agency)
	add(p.CanManageServices(), ServicesPath, "services", "banknote", agency)
	add(p.CanManageAgency(), BrandPath, "brand", "palette", agency)
	add(p.CanManageAgency(), PapersPath, "papers", "file", agency)
	add(p.CanManageAgency(), FieldsPath, "fields", "form", agency)
	add(p.CanManageAgency(), TagsPath, "tags", "tag", agency)
	add(p.CanManageAgency(), HolidaysPath, "holidays", "calendar", agency)
	add(p.CanManageAgency(), FilesPath, "files", "archive", agency)
	add(p.CanManageAgency(), AutomationsPath, "automations", "zap", agency)
	add(p.CanManageAgency(), MessagesPath, "messages", "mail", agency)
	// Nobody needs an empty page when there is nothing to turn on or off.
	add(p.CanManageAgency() && registry.Optional(), ModulesPath, "modules", "blocks", agency)
	if p.CanManageAgency() {
		for _, pack := range registry.Packs(p) {
			all = append(all, Section{CountryPath(pack.ID), pack.ID + ".module.name", pack.ID + ".module.settings_about", "globe", agency, pack.ID})
		}
	}
	add(p.CanManageRoles(), RolesPath, "roles", "key", people)
	add(p.CanManageAgency(), CodesPath, "codes", "lock", people)
	add(p.CanManageAgency(), ClientGroupsPath, "client_groups", "folder", clients)
	add(p.CanManageAgency(), ClientsPath, "clients", "form", clients)
	add(p.CanManagePortal(), PortalPath, "portal", "eye", clients)
	add(p.CanKeepAccesses(), AccessesPath, "accesses", "lock", clients)
	charged, automated := registry.Charged(p), registry.Automated(p)
	for _, resource := range registry.Resources() {
		if resource.Paper != nil && resource.Paper.Signing != nil && resource.Paper.Signing.Send != "" && resource.Inside == "" && resource.Allows(p) && p.CanManageAgency() {
			all = append(all, Section{SigningPath, "core.settings.signing", "core.settings.signing_about", "pencil", resource.Module + ".module.name", resource.Module})
		}
		if resource.StatusEditor != nil && resource.Allows(p) && p.HasPermission(resource.StatusEditor.Permission) {
			all = append(all, Section{
				StatusesPath(resource), resource.Key(resource.Module, "statuses"), resource.Key(resource.Module, "statuses_about"), "list-checks", resource.Module + ".module.name", resource.Module,
			})
		}
		if list := resource.ListEditor; list != nil && resource.Allows(p) && p.HasPermission(list.Permission) {
			all = append(all, Section{
				ListPath(resource), resource.Key(resource.Module, list.Name), resource.Key(resource.Module, list.Name+"_about"), list.Icon, resource.Module + ".module.name", resource.Module,
			})
		}
		// The Core has the pages about the money, and the module that has it says in which group they go.
		if resource == charged && len(registry.Gateways(p)) > 0 {
			all = append(all, Section{PaymentsPath, "core.settings.payments", "core.settings.payments_about", "banknote", resource.Module + ".module.name", resource.Module})
		}
		if resource == automated {
			all = append(all, Section{InvoicesPath, "core.settings.invoices", "core.settings.invoices_about", "file", resource.Module + ".module.name", resource.Module})
		}
		if library := resource.Library; library != nil && resource.Allows(p) && p.HasPermission(library.Permission) {
			all = append(all, Section{
				LibraryPath(resource), resource.Key(resource.Module, "templates"), resource.Key(resource.Module, "templates_about"), library.Icon, resource.Module + ".module.name", resource.Module,
			})
		}
	}

	return all
}

// CountryPath has the settings of a Country Pack.
func CountryPath(module string) string { return SettingsPath + "/country/" + module }

// LibraryPath is where the agency keeps the templates of a module. It is no part of the path of the records,
// because the address of a template would be like that of what one does to a record.
func LibraryPath(resource *modules.Resource) string { return "/app/" + resource.Path + "-templates" }

// StatusesPath is where the agency chooses the statuses of a kind of record.
func StatusesPath(resource *modules.Resource) string { return "/app/" + resource.Path + "/statuses" }

// ListPath is where the agency chooses the names of its [sdk.ListEditor].
func ListPath(resource *modules.Resource) string {
	return "/app/" + resource.Path + "/" + resource.ListEditor.Name
}
