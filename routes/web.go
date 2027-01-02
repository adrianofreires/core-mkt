package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/account"
	"github.com/adrianofreires/core-mkt/handlers/announcements"
	"github.com/adrianofreires/core-mkt/handlers/brand"
	"github.com/adrianofreires/core-mkt/handlers/clients"
	"github.com/adrianofreires/core-mkt/handlers/comments"
	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/home"
	"github.com/adrianofreires/core-mkt/handlers/hours"
	"github.com/adrianofreires/core-mkt/handlers/invitations"
	"github.com/adrianofreires/core-mkt/handlers/live"
	moduleshandler "github.com/adrianofreires/core-mkt/handlers/modules"
	"github.com/adrianofreires/core-mkt/handlers/notices"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/passwords"
	"github.com/adrianofreires/core-mkt/handlers/paying"
	"github.com/adrianofreires/core-mkt/handlers/portal"
	"github.com/adrianofreires/core-mkt/handlers/push"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/handlers/roles"
	"github.com/adrianofreires/core-mkt/handlers/search"
	"github.com/adrianofreires/core-mkt/handlers/secondfactor"
	"github.com/adrianofreires/core-mkt/handlers/sessions"
	"github.com/adrianofreires/core-mkt/handlers/settings"
	"github.com/adrianofreires/core-mkt/handlers/signin"
	"github.com/adrianofreires/core-mkt/handlers/signing"
	"github.com/adrianofreires/core-mkt/handlers/team"
	"github.com/adrianofreires/core-mkt/handlers/translations"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/branding"
	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/middleware"
)

// Web returns the routes of the Core and of the modules.
func Web(registry *modules.Registry) func(*routing.Router, *config.Config) {
	return func(route *routing.Router, _ *config.Config) { pages(route, registry) }
}

func pages(route *routing.Router, registry *modules.Registry) {
	route.Get("/", home.Root)

	route.Post("/auth/agency/logout", signin.Destroy)

	// On the sign-in page too.
	route.Get(branding.LogoPath+"/{checksum}", settings.Logo)

	entrance(route, middleware.TeamEntry)
	// The contacts of the clients have a door of their own, which the server keeps closed (EM-89).
	route.Middleware(middleware.RequirePortal{}, middleware.ReadOnlyPreview(portal.ExitPath)).Group(clientPortal)
	route.Middleware(middleware.RequirePortal{}).Group(guestLinks)

	route.Middleware(middleware.RequireSignIn{}).Group(func(route *routing.Router) {
		route.Get("/app", home.Show)
		route.Get(page.SettingsPath, settings.Index)
		route.Get(account.Path, account.Index)
		route.Get(account.ProfilePath, account.Show)
		route.Put(account.ProfilePath, account.Update)
		route.Post(account.Path+"/password", account.SendPassword)
		route.Get(account.AppearancePath, account.Appearance)
		route.Put(account.AppearancePath, account.SaveAppearance)
		route.Get("/app/sessions", sessions.Index)
		route.Delete("/app/sessions", sessions.DestroyOthers)
		route.Delete("/app/sessions/{session}", sessions.Destroy)

		route.Post(secondfactor.IdentityPath, secondfactor.ConfirmIdentity)
		route.Get(middleware.TeamEntry.TwoFactor, secondfactor.Index)
		route.Get(middleware.TeamEntry.RecoveryCodes, secondfactor.RecoveryCodes)
		route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
			route.Post(middleware.TeamEntry.TwoFactor, secondfactor.Start)
			route.Delete(middleware.TeamEntry.TwoFactor, secondfactor.Destroy)
			route.Post(middleware.TeamEntry.RecoveryCodes, secondfactor.RenewRecoveryCodes)
		})

		route.Get(announcements.Path, announcements.Index)
		route.Post(announcements.Path+"/{announcement}/read", announcements.Mark)
		route.Post(announcements.Path+"/{announcement}/read/undo", announcements.Unmark)
		route.Middleware(middleware.Reaches{If: (*auth.Principal).CanManageAnnouncements}).Group(func(route *routing.Router) {
			const one = announcements.Path + "/{announcement}"
			route.Get(announcements.AllPath, announcements.All)
			route.Get(announcements.Path+"/new", announcements.New)
			route.Post(announcements.Path, announcements.Store)
			route.Get(one+"/edit", announcements.Edit)
			route.Put(one, announcements.Update)
			route.Delete(one, announcements.Destroy)
			route.Post(one+"/end", announcements.End)
			route.Post(one+"/end/undo", announcements.Resume)
			route.Get(one+"/readers", announcements.Readers)
			route.Post(one+"/remind", announcements.Remind)
		})

		// What waits for the person to sign it for the agency.
		route.Get(signing.MinePath, signing.Mine)
		route.Get(signing.MinePath+"/{signing}", signing.Read)
		route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
			route.Post(signing.MinePath, signing.Sign)
		})

		route.Get(live.Path, live.Show)
		route.Get(search.Path, search.Index)
		route.Get(notices.Path, notices.Index)
		route.Get(notices.Path+"/latest", notices.Latest)
		route.Post(notices.Path+"/read", notices.MarkAll)
		route.Post(notices.Path+"/off", notices.TurnOff)
		route.Put(notices.Path+"/mutes", notices.SetMute)
		route.Get(notices.PreferencesPath, notices.Preferences)
		route.Put(notices.PreferencesPath, notices.SavePreferences)
		route.Post(notices.Path+"/{notice}/open", notices.Open)
		route.Get(notices.Path+"/{notice}/go", notices.Open) // From a notification, which opens an address.
		browsers(route, push.Path)
		route.Post(notices.Path+"/{notice}/read", notices.Mark)
		route.Post(notices.Path+"/{notice}/later", notices.Later)
		route.Post(notices.Path+"/{notice}/mute", notices.Mute)
		route.Get(notices.RemindersPath, notices.Reminders)
		route.Post(notices.RemindersPath, notices.Remind)
		route.Get(notices.RemindersPath+"/people", notices.People)
		route.Delete(notices.RemindersPath+"/{reminder}", notices.Forget)

		// Who sees the record decides who reaches its comments.
		route.Get(comments.Path+"/people", comments.People)
		route.Post(comments.Path, comments.Store)
		route.Put(comments.Path+"/{comment}", comments.Update)
		route.Delete(comments.Path+"/{comment}", comments.Destroy)
		route.Post(comments.Path+"/{comment}/restore", comments.Restore)
		route.Put(comments.Path+"/{comment}/aware", comments.Mark)
		route.Put(comments.Path+"/{comment}/resolved", comments.Resolve)
		// The same for its files.
		route.Post(files.Path, files.Start)
		route.Post(files.Path+"/links", files.Link)
		route.Post(files.Path+"/{file}/sent", files.Sent)
		route.Get(files.Path+"/{file}/open", files.Open)
		route.Post(files.Path+"/{file}/copies", files.Copy)
		route.Put(files.Path+"/{file}", files.Update)
		route.Delete(files.Path+"/{file}", files.Destroy)
		route.Post(files.Path+"/{file}/restore", files.Restore)
		// What the client of a record sees, and what the agency writes to them. The store checks the permission.
		route.Middleware(middleware.RequirePortal{}).Group(func(route *routing.Router) {
			route.Put(files.Path+"/{file}/shown", files.Reveal)
			route.Post(records.MessagesPath, records.SendMessage)
			route.Delete(records.MessagesPath+"/{message}", records.EraseMessage)
		})

		// Each one checks what the person may do with the hours. The lists are records of the Core.
		route.Get(hours.Path, hours.Index)
		route.Get(hours.Path+"/records", hours.Records)
		route.Get(hours.Path+"/offer", hours.Offer)
		route.Put(hours.Path+"/values", hours.Value)
		route.Post(hours.TimerPath, hours.Start)
		route.Post(hours.TimerPath+"/stop", hours.Stop)
		route.Post(hours.TimerPath+"/begin", hours.Begin)
		route.Post(hours.TimerPath+"/record", hours.Assign)
		route.Post(hours.TimerPath+"/resume/{since}", hours.Resume)
		route.Post(hours.EntriesPath, hours.Store)
		route.Put(hours.EntriesPath+"/{entry}", hours.Update)
		route.Delete(hours.EntriesPath+"/{entry}", hours.Destroy)
		route.Post(hours.EntriesPath+"/{entry}/restore", hours.Restore)

		// Also for whoever sees only the projects of a client. Its checksum gives access.
		route.Get(records.FieldsPath+"/{field}/records", records.Offered)
		route.Get(clients.LogosPath+"/{client}/{checksum}", clients.Logo)
		// Only one's own, unless one manages the team.
		route.Get(staff.PhotosPath+"/{member}/{checksum}", team.Photo)
		records.Routes(route, registry)

		// Each one asks whether the person sees the record, whose client may be one that they do not see (EM-87).
		route.Get(brand.Path+"/{key}/{record}", brand.Shared)
		route.Get(brand.Path+"/{key}/{record}/files/{file}/open", brand.File)
		route.Get(brand.Path+"/{key}/{record}/files/{file}/picture", brand.Picture)
		route.Get(brand.FontsPath, brand.SearchFonts)
		route.Get(brand.FontsPath+"/{family}/{weight}", brand.SampleFont)
		route.Get(brand.FontsPath+"/{family}/download", brand.DownloadFont)

		// The form of a client looks numbers up, and so does that of a company of the agency.
		route.Middleware(middleware.Allow{If: func(p *auth.Principal) bool { return p.CanEditClients() || p.CanManageAgency() }}).Group(func(route *routing.Router) {
			route.Post(clients.LookupPath, clients.Lookup)
		})

		// Which clients each person sees is up to the database (EM-41). The others answer 404.
		route.Middleware(middleware.Allow{If: (*auth.Principal).CanSeeClients}).Group(func(route *routing.Router) {
			route.Get(clients.Path+"/{client}", clients.Show)
			route.Get(clients.Path+"/{client}/{tab}", clients.Tab) // Each one asks whether the person may see it.
			route.Middleware(clients.RequireAccesses{}, secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(clients.Path+"/{client}/accesses/{access}/reveal", clients.RevealAccess)
			})
			route.Middleware(clients.RequireAccesses{Keeps: true}).Group(func(route *routing.Router) {
				route.Get(clients.Path+"/{client}/accesses/new", clients.CreateAccess)
				route.Get(clients.Path+"/{client}/accesses/{access}", clients.EditAccess)
				route.Get(clients.Path+"/{client}/accesses/{access}/log", clients.AccessLog)
				route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
					route.Post(clients.Path+"/{client}/accesses", clients.StoreAccess)
					route.Put(clients.Path+"/{client}/accesses/{access}", clients.UpdateAccess)
					route.Delete(clients.Path+"/{client}/accesses/{access}", clients.DestroyAccess)
				})
				route.Middleware(clients.RequirePortalAccesses{}).Group(func(route *routing.Router) {
					route.Post(clients.Path+"/{client}/accesses/asks", clients.StoreAsk)
					route.Post(clients.Path+"/{client}/accesses/{access}/ask", clients.StoreAsk)
					route.Post(clients.Path+"/{client}/accesses/{access}/ask/again", clients.RemindAsk)
					route.Delete(clients.Path+"/{client}/accesses/{access}/ask", clients.CancelAsk)
					route.Post(clients.Path+"/{client}/accesses/{access}/portal", clients.ShowAccess)
					route.Delete(clients.Path+"/{client}/accesses/{access}/portal", clients.HideAccess)
					route.Post(clients.Path+"/{client}/accesses/{access}/portal/undo", clients.UndoAccess)
				})
			})
			route.Get(clients.Path+"/{client}/brand/files/{file}/open", brand.File)
			route.Get(clients.Path+"/{client}/brand/files/{file}/picture", brand.Picture)
			route.Post(clients.Path+"/{client}/notes", clients.StoreNote)
			route.Delete(clients.Path+"/{client}/notes/{note}", clients.DestroyNote)
			route.Middleware(middleware.Allow{If: (*auth.Principal).CanEditClients}).Group(func(route *routing.Router) {
				route.Get(clients.Path+"/new", clients.Create)
				route.Post(clients.Path, clients.Store)
				route.Get(clients.Path+"/{client}/edit", clients.Edit)
				route.Put(clients.Path+"/{client}", clients.Update)
				route.Post(clients.Path+"/{client}/corrections/{correction}", clients.AnswerCorrection)
				route.Post(clients.Path+"/{client}/archive", clients.Archive)
				route.Delete(clients.Path+"/{client}/archive", clients.Restore)
				route.Post(clients.Path+"/{client}/logo", clients.StoreLogo)
				route.Delete(clients.Path+"/{client}/logo", clients.DestroyLogo)

				route.Get(clients.Path+"/{client}/channels/new", clients.CreateChannel)
				route.Get(clients.Path+"/{client}/channels/{channel}", clients.EditChannel)
				route.Post(clients.Path+"/{client}/channels", clients.StoreChannel)
				route.Put(clients.Path+"/{client}/channels/{channel}", clients.UpdateChannel)
				route.Delete(clients.Path+"/{client}/channels/{channel}", clients.DestroyChannel)
				route.Middleware(clients.RequirePortalAccesses{}).Group(func(route *routing.Router) {
					route.Put(clients.Path+"/{client}/channels/{channel}/portal", clients.ShowChannel)
					route.Put(clients.Path+"/{client}/channel-filling", clients.LetFillChannels)
				})

				route.Put(clients.Path+"/{client}/brand/{section}", brand.Save)
				route.Post(clients.Path+"/{client}/brand/{section}/undo", brand.Undo)

				route.Get(clients.Path+"/{client}/contacts/new", clients.CreateContact)
				route.Post(clients.Path+"/{client}/contacts", clients.StoreContact)
				route.Get(clients.Path+"/{client}/contacts/{contact}", clients.EditContact)
				route.Put(clients.Path+"/{client}/contacts/{contact}", clients.UpdateContact)
				route.Delete(clients.Path+"/{client}/contacts/{contact}", clients.DestroyContact)
				route.Post(clients.Path+"/{client}/contacts/{contact}/main", clients.MainContact)
			})
			// Who enters the portal. An invitation, and whatever opens it again, gives access to it.
			route.Middleware(middleware.RequirePortal{}, middleware.Reaches{If: (*auth.Principal).CanInviteContacts}).Group(func(route *routing.Router) {
				const access = clients.Path + "/{client}/contacts/{contact}/portal"
				route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
					route.Post(access, clients.InviteToPortal)
					route.Post(access+"/invitation", clients.RenewPortalInvitation)
					route.Delete(access+"/suspension", clients.RestorePortal)
					route.Delete(access+"/two-factor", clients.ResetPortalFactor)
				})
				route.Put(access, clients.SavePortalAreas)
				route.Put(clients.Path+"/{client}/contacts/{contact}/approver", clients.SetApprover)
				route.Put(clients.Path+"/{client}/contacts/{contact}/mails", clients.SetContactMail)
				route.Put(clients.Path+"/{client}/approval-links", clients.SetApprovalLinks)
				route.Delete(access+"/invitation", clients.CancelPortalInvitation)
				route.Post(access+"/invitation/undo", clients.RestorePortalInvitation)
				route.Post(access+"/suspension", clients.SuspendPortal)
			})
			route.Middleware(middleware.RequirePortal{}, middleware.Reaches{If: (*auth.Principal).CanPreviewPortal}).Group(func(route *routing.Router) {
				route.Post(clients.Path+"/{client}/preview", clients.PreviewPortal)
			})
			route.Middleware(middleware.Allow{If: (*auth.Principal).CanAssignClients}).Group(func(route *routing.Router) {
				route.Put(clients.Path+"/{client}/team", clients.Assign)
			})
		})

		route.Middleware(middleware.Allow{If: (*auth.Principal).CanManageTeam}).Group(func(route *routing.Router) {
			route.Get(invitations.Path, invitations.Index)
			// Whoever joins the team gets access to it.
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(invitations.Path, invitations.Store)
				route.Post(invitations.Path+"/{invitation}/resend", invitations.Resend)
			})
			route.Delete(invitations.Path+"/{invitation}", invitations.Destroy)

			// The list is a list of records of the Core.
			route.Get(team.Path+"/new", team.New)
			route.Get(team.Path+"/{member}", team.Show)
			route.Get(team.Path+"/{member}/{tab}", team.Tab) // Each one asks whether the person may see it.
			route.Get(team.Path+"/{member}/edit", team.Edit)
			route.Get(team.Path+"/{member}/open-work", team.Work)
			route.Put(team.Path+"/{member}/profile", team.Update)
			route.Post(team.Path+"/{member}/notes", team.StoreNote)
			route.Delete(team.Path+"/{member}/notes/{note}", team.DestroyNote)
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Put(team.Path+"/{member}/access", team.SaveAccess)
				route.Delete(team.Path+"/{member}", team.Destroy)
				route.Post(team.Path+"/{member}/suspension", team.Suspend)
				route.Delete(team.Path+"/{member}/suspension", team.Reactivate)
				route.Delete(team.Path+"/{member}/two-factor", team.ResetSecondFactor)
			})
		})

		route.Middleware(middleware.Allow{If: (*auth.Principal).CanKeepAccesses}).Group(func(route *routing.Router) {
			route.Get(page.AccessesPath, settings.Accesses)
		})
		route.Middleware(middleware.Reaches{If: (*auth.Principal).CanManagePortal}).Group(func(route *routing.Router) {
			route.Get(page.PortalPath, settings.Portal)
			route.Middleware(middleware.RequirePortal{}).Group(func(route *routing.Router) {
				route.Put(page.PortalPath+"/areas/{area}", settings.TurnPortalArea)
				route.Put(page.PortalPath+"/second-factor", settings.SavePortalFactor)
				route.Put(page.PortalPath+"/welcome", settings.SavePortalWelcome)
				route.Put(page.PortalPath+"/invite", settings.SavePortalInvite)
				route.Put(page.PortalPath+"/rules", settings.SavePortalRules)
				route.Put(page.PortalPath+"/mails/{template}", settings.TurnPortalMail)
				route.Put(page.PortalPath+"/links", settings.SavePortalLinks)
				route.Put(page.PortalPath+"/announcements", settings.SavePortalAnnouncements)
				route.Put(page.PortalPath+"/fields/{field}", settings.TurnPortalField)
			})
		})
		route.Middleware(middleware.Allow{If: (*auth.Principal).CanManageAgency}).Group(func(route *routing.Router) {
			route.Get(page.AgencyPath, settings.Agency)
			route.Put(page.AgencyPath, settings.SaveAgency)
			route.Get(page.CompaniesPath, settings.Companies)
			route.Post(page.CompaniesPath, settings.StoreCompany)
			route.Get(page.CompaniesPath+"/new", settings.CreateCompany)
			route.Get(page.CompaniesPath+"/{company}", settings.Company)
			route.Put(page.CompaniesPath+"/{company}", settings.UpdateCompany)
			route.Post(page.CompaniesPath+"/{company}/default", settings.ChooseCompany)
			route.Post(page.CompaniesPath+"/{company}/archive", settings.ArchiveCompany)
			route.Delete(page.CompaniesPath+"/{company}/archive", settings.RestoreCompany)
			route.Post(page.CompaniesPath+"/{company}/signers", settings.StoreSigner)
			route.Put(page.CompaniesPath+"/{company}/signers/{signer}", settings.UpdateSigner)
			route.Delete(page.CompaniesPath+"/{company}/signers/{signer}", settings.DestroySigner)
			route.Get(page.BrandPath, settings.Brand)
			route.Post(page.BrandPath, settings.SaveBrand)
			route.Get(page.PapersPath, settings.Papers)
			route.Post(page.PapersPath, settings.SavePapers)
			route.Get(page.SigningPath, settings.Signing)
			route.Put(page.SigningPath, settings.SaveSigning)
			route.Get(page.CodesPath, settings.Codes)
			route.Put(page.CodesPath, settings.SaveCodes)
			route.Get(page.TagsPath, settings.Tags)
			route.Post(page.TagsPath, settings.StoreTag)
			route.Put(page.TagsPath+"/{tag}", settings.UpdateTag)
			route.Get(page.ClientGroupsPath, settings.ClientGroups)
			route.Post(page.ClientGroupsPath, settings.StoreClientGroup)
			route.Put(page.ClientGroupsPath+"/{group}", settings.UpdateClientGroup)
			route.Delete(page.ClientGroupsPath+"/{group}", settings.DestroyClientGroup)
			route.Get(page.ClientsPath, settings.Clients)
			route.Put(page.ClientsPath, settings.SaveClients)
			route.Get(page.FieldsPath, settings.Fields)
			route.Post(page.FieldsPath, settings.StoreField)
			route.Put(page.FieldsPath+"/{field}", settings.UpdateField)
			route.Put(page.FieldsPath+"/{field}/place", settings.MoveField)
			route.Put(page.FieldsPath+"/{field}/enabled", settings.TurnField)
			route.Get(page.HolidaysPath, settings.Holidays)
			route.Post(page.HolidaysPath, settings.StoreHoliday)
			route.Put(page.HolidaysPath+"/{holiday}", settings.UpdateHoliday)
			route.Put(page.HolidaysPath+"/country/{module}", settings.ChooseHoliday)
			route.Delete(page.HolidaysPath+"/{holiday}", settings.DestroyHoliday)
			route.Get(page.FilesPath, settings.Files)
			route.Put(page.FilesPath, settings.SaveFiles)
			route.Get(page.AutomationsPath, settings.Automations)
			route.Get(page.AutomationsPath+"/{rule}", settings.Automation)
			route.Put(page.AutomationsPath+"/{rule}", settings.SaveAutomation)
			route.Put(page.AutomationsPath+"/{rule}/enabled", settings.TurnAutomation)
			route.Get(page.AutomationsPath+"/{rule}/preview", settings.PreviewAutomation)
			route.Post(page.AutomationsPath+"/{rule}/run", settings.RunAutomation)
			route.Get(page.MessagesPath, settings.Messages)
			route.Get(page.MessagesPath+"/{template}", settings.Message)
			route.Put(page.MessagesPath+"/{template}", settings.SaveMessage)
			route.Put(page.MessagesPath+"/{template}/enabled", settings.TurnMessage)
			route.Post(page.MessagesPath+"/{template}/test", settings.TryMessage)
			route.Delete(page.MessagesPath+"/{template}/{locale}", settings.ResetMessage)
			// Nobody can take these back.
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Delete(page.FieldsPath+"/{field}", settings.DestroyField)
				route.Post(page.TagsPath+"/{tag}/join", settings.JoinTag)
				route.Delete(page.TagsPath+"/{tag}", settings.DestroyTag)
			})

			route.Get(page.CountryPath("{module}"), settings.Country)
			route.Put(page.CountryPath("{module}"), settings.SaveCountry)
			route.Get(moduleshandler.Path, moduleshandler.Index)
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(moduleshandler.Path+"/{module}/activation", moduleshandler.Enable)
				route.Delete(moduleshandler.Path+"/{module}/activation", moduleshandler.Disable)
			})
		})

		// These say by themselves who may open them, and who may make each choice.
		route.Get(page.InvoicesPath, settings.Invoices)
		route.Post(page.InvoicesPath+"/creating", settings.TurnCreating)
		route.Post(page.InvoicesPath+"/sending", settings.TurnSending)
		route.Post(page.InvoicesPath+"/reminding", settings.SetReminders)

		route.Middleware(middleware.Allow{If: (*auth.Principal).CanConnect}).Group(func(route *routing.Router) {
			route.Get(page.PaymentsPath, settings.Payments)
			route.Delete(page.PaymentsPath+"/checks/{payment}", settings.SolvePayment)
			// Whoever changes this decides where the money goes.
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(page.PaymentsPath+"/{gateway}/key", settings.TryGateway)
				route.Post(page.PaymentsPath+"/{gateway}", settings.ConnectGateway)
				route.Put(page.PaymentsPath+"/{connection}", settings.ChangeGateway)
				route.Put(page.PaymentsPath+"/routes", settings.ChooseRoutes)
				route.Put(page.PaymentsPath+"/{connection}/key", settings.RenewGateway)
				route.Delete(page.PaymentsPath+"/{connection}", settings.DisconnectGateway)
			})
		})

		route.Middleware(middleware.Allow{If: (*auth.Principal).CanManageServices}).Group(func(route *routing.Router) {
			route.Get(page.ServicesPath, settings.Services)
			route.Post(page.ServicesPath, settings.StoreService)
			route.Post(page.ServicesPath+"/import", settings.ImportServices)
			route.Put(page.ServicesPath+"/{service}", settings.UpdateService)
			route.Delete(page.ServicesPath+"/{service}", settings.RemoveService)
			route.Post(page.ServicesPath+"/{service}/restore", settings.RestoreService)
		})

		route.Middleware(middleware.Allow{If: (*auth.Principal).CanManageRoles}).Group(func(route *routing.Router) {
			route.Get(roles.Path, roles.Index)
			route.Get(roles.Path+"/new", roles.Create)
			route.Get(roles.Path+"/{role}", roles.Show)
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(roles.Path, roles.Store)
				route.Put(roles.Path+"/{role}", roles.Update)
				route.Delete(roles.Path+"/{role}", roles.Destroy)
			})
		})
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}

// entrance has the pages of whoever is not in yet.
func entrance(route *routing.Router, entry middleware.Entry) {
	route.Get(entry.SignIn, signin.Show)
	route.Post(entry.SignIn, signin.Store)

	route.Get(entry.SecondFactor, secondfactor.Show)
	route.Post(entry.SecondFactor, secondfactor.Store)
	route.Get(entry.Setup, secondfactor.Setup)
	route.Post(entry.Setup, secondfactor.Enable)

	route.Get(entry.Forgot, passwords.Request)
	route.Post(entry.Forgot, passwords.Send)
	route.Get(entry.Reset, passwords.Edit)
	route.Post(entry.Reset, passwords.Update)
	route.Post(entry.Reset+"/open", passwords.Open)

	route.Get(entry.Invitation, invitations.Show)
	route.Post(entry.Invitation, invitations.Accept)
	route.Post(entry.Invitation+"/open", invitations.Open)
}

// clientPortal has the pages of the contacts of the clients. None of them says of which client it is: the session does.
func clientPortal(route *routing.Router) {
	entrance(route, middleware.PortalEntry)
	route.Post(portal.SignOut, signin.Destroy)
	route.Get(portal.LogoPath+"/{checksum}", settings.Logo)
	route.Get(portal.EnterPath, portal.Enter)
	route.Post(portal.EnterPath+"/open", portal.OpenPreview)
	route.Post(portal.ExitPath, portal.ExitPreview)

	route.Middleware(middleware.RequireSignIn{}).Group(func(route *routing.Router) {
		route.Get(portal.Path, portal.Home)
		route.Get(portal.CompanyPath, portal.Company)
		route.Get(brand.PortalPath, portal.Brand)
		route.Get(brand.PortalPath+"/files/{file}/open", brand.PortalFile)
		route.Get(brand.PortalPath+"/files/{file}/picture", brand.PortalPicture)
		route.Get(brand.PortalFontsPath+"/{family}/{weight}", brand.SampleFont)
		route.Get(brand.PortalFontsPath+"/{family}/download", brand.DownloadFont)
		route.Get(portal.AccountPath, portal.Account)
		route.Get(portal.ClientLogoPath+"/{checksum}", portal.ClientLogo)
		route.Get(portal.AnnouncementsPath, portal.Announcements)
		route.Middleware(portal.RequireAccesses{}).Group(func(route *routing.Router) {
			route.Get(portal.AccessesPath, portal.Accesses)
			route.Middleware(portal.Guarded{}, secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(portal.AccessesPath+"/protect", portal.Protect)
			})
			route.Middleware(portal.Guarded{}, portal.RequireAccesses{Writes: true}, secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(portal.AccessesPath, portal.SendAccess)
				route.Post(portal.AccessesPath+"/{access}/send", portal.SendAccess)
				route.Put(portal.AccessesPath+"/{access}/password", portal.ChangeAccess)
				route.Delete(portal.AccessesPath+"/{access}/password", portal.EraseAccess)
				route.Delete(portal.AccessesPath+"/{access}/invitation", portal.UninviteAccess)
			})
		})
		// What the agency showed of its work. Each one is opened as the contact, whom the policies show only what is theirs.
		route.Get(portal.FilesPath, portal.Files)
		route.Get(portal.FilesPath+"/{file}/open", portal.OpenFile)
		// The document that waits for the signature of the contact, before the addresses of the kinds.
		route.Get(signings.PortalPath+"/{recipient}", signing.Portal)
		route.Get(signings.PortalPath+"/{recipient}/file", signing.PortalFile)
		route.Get(signings.PortalPath+"/{recipient}/logo", signing.PortalLogo)
		route.Get(portal.Path+"/{kind}", portal.Works)
		route.Get(portal.Path+"/{kind}/{record}", portal.Work)
		route.Get(portal.Path+"/{kind}/{record}/files/{file}/open", portal.ApprovalFile)
		route.Get(portal.SignedPath+"/{kind}/{record}/{paper}", portal.SignedDocument)
		route.Get(portal.SignedPath+"/{kind}/{record}/logo", portal.DocumentLogo)

		route.Middleware(portal.Guarded{}).Group(func(route *routing.Router) {
			route.Put(portal.AccountPath, portal.SaveAccount)
			route.Post(portal.AccountPath+"/password", portal.SendPassword)
			route.Put(portal.AccountPath+"/mails", portal.SaveMail)
			// What the person hears of. In a preview there is none of it, because it is of the person.
			route.Get(portal.NoticesPath, portal.Notices)
			route.Post(portal.AnnouncementsPath+"/{announcement}/read", portal.ReadAnnouncement)
			route.Post(portal.AnnouncementsPath+"/{announcement}/read/undo", portal.UnreadAnnouncement)
			route.Get(portal.NoticesPath+"/latest", portal.LatestNotices)
			route.Post(portal.NoticesPath+"/read", portal.ReadNotices)
			route.Post(portal.NoticesPath+"/{notice}/open", portal.OpenNotice)
			route.Get(portal.NoticesPath+"/{notice}/go", portal.OpenNotice)
			browsers(route, push.PortalPath)
			route.Delete(portal.AccountPath+"/sessions", portal.EndOthers)
			route.Get(portal.PhotoPath+"/{checksum}", portal.Photo)
			route.Post(portal.SwitchPath, portal.Switch)
			route.Post(signings.PortalPath+"/{recipient}/code", signing.PortalCode)
			route.Post(signings.PortalPath+"/{recipient}/visits", signing.PortalVisit)
			for word, say := range signing.PortalWords {
				route.Post(signings.PortalPath+"/{recipient}/"+word, say)
			}
			approving(route, portal.Path)
			route.Post(portal.CompanyPath+"/corrections", portal.AskCorrection)
			route.Delete(portal.CompanyPath+"/corrections/{correction}", portal.CancelCorrection)
			route.Post(portal.CompanyPath+"/confirm", portal.ConfirmCompany)
			route.Post(portal.ChannelsPath, portal.SaveChannel)
			route.Put(portal.ChannelsPath+"/{channel}", portal.SaveChannel)
			route.Delete(portal.ChannelsPath+"/{channel}", portal.DestroyChannel)
			route.Post(portal.MessagesPath, portal.Answer)
			route.Post(portal.FilesPath, portal.StartFile)
			route.Post(portal.FilesPath+"/{file}/sent", portal.FileSent)
			route.Post(secondfactor.PortalIdentityPath, secondfactor.ConfirmIdentity)
			route.Get(middleware.PortalEntry.TwoFactor, secondfactor.Index)
			route.Get(middleware.PortalEntry.RecoveryCodes, secondfactor.RecoveryCodes)
			route.Middleware(secondfactor.RequireIdentity{}).Group(func(route *routing.Router) {
				route.Post(middleware.PortalEntry.TwoFactor, secondfactor.Start)
				route.Delete(middleware.PortalEntry.TwoFactor, secondfactor.Destroy)
				route.Post(middleware.PortalEntry.RecoveryCodes, secondfactor.RenewRecoveryCodes)
			})
		})

		route.Get(portal.Path+"/{rest...}", portal.Missing)
	})
}

// browsers has what a person does with the notifications of their browsers, on either side.
func browsers(route *routing.Router, base string) {
	const one = "/devices/{device}"
	route.Get(base+"/key", push.Key)
	route.Post(base+"/devices", push.Turn)
	route.Post(base+"/here", push.Here)
	route.Post(base+"/off", push.Off)
	route.Post(base+one+"/test", push.Test)
	route.Post(base+one+"/stop", push.Stop)
	route.Post(base+one+"/stop/undo", push.Resume)
	route.Put(base+"/kinds", push.Choose)
	route.Put(base+"/hours", push.Hours)
	route.Post(base+"/dismiss", push.Dismiss)
}

// approving has what a contact does with what the agency sent to approve, in the portal or by a link.
func approving(route *routing.Router, base string) {
	const of = "/{kind}/{record}"
	route.Post(base+of+"/answer", portal.AnswerApproval)
	route.Post(base+of+"/notes", portal.CommentApproval)
	route.Delete(base+of+"/notes/{note}", portal.EraseApprovalComment)
}

// guestLinks has the pages of who came by a link and a code (EM-91).
func guestLinks(route *routing.Router) {
	route.Get(portal.GuestPath, portal.Link)
	route.Post(portal.GuestPath+"/open", portal.OpenLink)
	route.Post(portal.GuestPath+"/code", portal.SendCode)
	route.Post(portal.GuestPath+"/enter", portal.EnterLink)
	route.Post(portal.GuestPath+"/leave", portal.LeaveLink)
	// The link at the end of an e-mail opens only the choice of e-mails, so it asks for no code.
	route.Get(portal.MailsPath, portal.Mails)
	route.Post(portal.MailsPath+"/open", portal.OpenMails)
	route.Put(portal.MailsPath, portal.SaveMails)
	// Whoever signs a document has only its link (EM-111). Each page asks again whether it works, and what it lets them do.
	route.Get(signings.Path, signing.Guest)
	route.Post(signings.Path+"/open", signing.Open)
	route.Post(signings.Path+"/code", signing.SendCode)
	route.Post(signings.Path+"/prove", signing.Prove)
	route.Post(signings.Path+"/visits", signing.Visit)
	for word, say := range signing.Words {
		route.Post(signings.Path+"/"+word, say)
	}
	route.Get(signings.Path+"/file", signing.File)
	route.Get(signings.Path+"/logo", signing.Logo)
	// As whoever pays an invoice (EM-148).
	route.Get(paylinks.Path, paying.Show)
	route.Post(paylinks.Path+"/open", paying.Open)
	route.Post(paylinks.Path+"/visits", paying.Visit)
	route.Get(paylinks.Path+"/file", paying.File)
	route.Post(paylinks.Path+"/pay", paying.Pay)
	route.Post(paylinks.Path+"/automatic/stop", paying.Leave)
	route.Middleware(portal.RequireCode{}).Group(func(route *routing.Router) {
		route.Get(portal.GuestPath+"/{kind}/{record}", portal.ByLink)
		route.Get(portal.GuestPath+"/{kind}/{record}/files/{file}/open", portal.ApprovalFile)
		approving(route, portal.GuestPath)
	})
}

// Bare holds the routes without a session or cookies.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/i18n/{version}/{file}", translations.Show)
	route.Get(push.WorkerPath, push.Worker)
	route.Get(push.IconPath+"/{size}", push.Icon)
	route.Get(push.FaviconPath, push.Favicon)
	route.Get(push.ManifestPath, push.Manifest)
	route.Get(push.PortalManifestPath, push.PortalManifest)
	route.Post(gateways.HookPath+"/{provider}/{connection}", paying.Warned)
	route.Middleware(middleware.RequirePortal{}).Group(func(route *routing.Router) {
		route.Get(signings.ImagePath+"/{image}", signing.Image)
	})
}
