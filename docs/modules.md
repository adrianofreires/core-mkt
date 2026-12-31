# How to create a module

*[Em português](./modules.pt-BR.md)*

A module adds a part to Core MKT, such as projects or finance: its tables, its records, and what each person may do with them. It is Go code that becomes a part of the same program. This guide follows [`modules/example`](../modules/example), a small module that works and that you can copy.

An application that only exchanges data with Core MKT, in any language and with any license, is not a module: it will use the public API (ADR-06), which does not exist yet.

## 1. What a module has, and what the Core does

| The module | The Core |
| --- | --- |
| Tables in a schema of its own, `mod_<id>` | Creates the schema, runs the migrations, and keeps agencies apart |
| Which records exist and what their fields are | Draws the list, the page, and the form. A module has no React and no routes |
| Which permissions exist | Shows them in the roles, and checks them in every request |
| Texts in English and in Portuguese | Shows each person those of their language |
| The rules of the business | Sessions, transactions, audit trail, notices, comments, hours, files, tags, custom fields |

The code of a module imports the package `sdk/` and a short list of packages of Go. It never imports `internal/`, never opens a connection, and never reaches the network.

## 2. Start from the example

You need the [local development](../README.md#local-development) running. In this guide the new module is `meetings`:

```bash
cp -r modules/example modules/meetings
grep -rl example modules/meetings | xargs sed -i 's/example/meetings/g'   # On a Mac: sed -i ''
```

Add it to [`modules.yaml`](../modules.yaml):

```yaml
    - id: meetings
      source: ./modules/meetings
      version: 0.1.0
```

Then compile it in, certify it, and create its tables:

```bash
go generate ./bootstrap
make certify MODULE=meetings
make migrate
```

Start the application. The module is off in every agency until an owner turns it on in **Settings, Modules**. After that, its records are in the menu.

A module from another repository has the path of its Go package in `source`, after a `go get`. The package needs a function `New() sdk.Module`.

## 3. The files

**`module.json`** says what the module is. The `id` also names the schema, and starts every permission, text, and address. `core_sdk_version` is the version of the SDK that it was written for (`sdk.Version`). Until 1.0.0, a module runs only on the same minor version: one written for 0.9.0 needs a new version of itself for 0.10.0.

**`migrations/`** has the tables. A migration that left in a version never changes again: a correction is a new one, at the end of `Migrations()`. Every table needs:

- `tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE`.
- `ENABLE` and `FORCE ROW LEVEL SECURITY`.
- Policies and grants `TO erp_app`, and to nobody else, that say who sees what inside an agency. `erp:migrate` gives the same to the role of the module. `core.rls_in_scope(client, author, people)` gives the data scope of a role the same meaning in every module.

**`lang/en.json` and `lang/pt-BR.json`** have every text. A screen never has a fixed text: a field has the key, such as `meetings.idea.name`. `Resource.TextKeys` lists what the Core asks for, and the application does not start while one is missing.

**`example.go`** puts the module together, and `Resources()` describes the records.

**`ideas.go`** has the functions of the records: `List`, `Show`, `Form`, `Save`, `SetStatus`, `Delete`, `Search`, and `SearchTexts`. Each one receives an `sdk.Tx`, which is already inside the transaction of the person who asked.

## 4. Rules that save you trouble

- **What someone does not see does not exist.** Answer `sdk.ErrNotFound`, and never "you may not". The policies of the tables do most of this work: a query simply does not find the row.
- **Lock before you change** (`SELECT ... FOR UPDATE`), and compare what is there with what the person saw. `setStatus` of the example shows how, with `sdk.Changed`.
- **Write only in your own tables.** Your statements run as a PostgreSQL role of the module, such as `erp_mod_meetings`, and the database refuses everything else, with `sdk.ErrOutOfScope`. Never join tables of another module.
- **Read little of the Core.** The role reads `core.tenants`, `memberships`, `roles`, `parties`, `party_roles`, `party_relationships`, `party_assignments`, and the names in `core.users`, always as the person who asked. Passwords, sessions, secrets, e-mails of the team, comments, and hours are closed. What you need from there, or need to change, goes through `sdk.Tx`: people, tags, codes, notices, and hours. Locking a row of the Core (`FOR UPDATE`) counts as a change.
- **Money is a `BIGINT`** in the smallest unit, with its currency. Never a `FLOAT`. What was invoiced is never deleted: a correction is a new entry.
- **An approval is a record of its own**, which nobody changes, with a copy of what was approved.
- **`WholeAgency` reaches what the person does not see.** Use it to decide, and never show what it reads.
- **IDs come from `sdk.NewID`,** dates without a time are `DATE`, and a long list goes page by page after the last record, as in the example.
- **Count days with `Tx.Calendar`.** It has the days of the week with work and the holidays of the agency: `Later`, `Earlier`, `Workday`, and `Works` do the counting. Never assume a weekend, because each agency chooses its days. The table of holidays is closed to modules.
- **The page of a client has a tab for your records** when you set `Resource.OfClient`. The Core draws the tab, with the same list, filters, and views, for whoever may read the records, while the module is on. It sends you the ID of the client in `ListQuery.With["client"]`, and `List`, `Matching`, and `Board` return only the records of that client. For a new record, `Form` receives it in `Target.With["client"]`, to choose the client before the person does. The Core has already checked that the person sees the client. `Resource.OfPerson` does the same on the page of someone of the team, with the ID of their membership in `ListQuery.With["person"]`: return the records that this person works on, and still only those that whoever looks may read.
- **Whatever someone registers has custom fields.** The agency creates them in the settings, and each kind of record of your module has them from the start: the Core keeps the values, and puts them in the form, on the page, in the list, in the filters, in an import, and in an export. Your part is small. Call `sdk.Where.Narrow` in `List`, `Board`, and `Matching`. Put the ID of each record in `sdk.Table.IDs` and `sdk.DocumentPart.ID` of what you export. Call `Tx.CopyFields` where you create a record from another one, outside of `Save`. So make each thing that people register a `sdk.Resource` of its own, and not a list inside another record. The text `fields_example` of the kind, which is optional, suggests what to create.
- **Name new work in `notice_new`.** A kind of record that tells `NoticeAssigned` needs this text, such as "2 new tasks", because the e-mail about it uses it on its own.
- **Say what happened with `Tx.Publish`,** in the transaction of the change, for each `sdk.Topic` of `Resource.Topics`. Give IDs, dates, and values of a list, and never a name or a text. A topic has a version: a new detail may enter, but one that leaves or changes its meaning takes the next version. Nothing listens to them yet, and the automations of the agency will. A `sdk.Bulk` with a `Version` is what they may do to a record, so do not give one to what cannot be undone.
- **A rule of `Resource.Rules` only finds the records.** The Core chooses the hour, leaves out who does not see a record, repeats nothing, and has the screen. `Find` looks at the whole agency, and gives another `Mark` when the same record is news again, such as another due date.
- **What nobody will finish is cancelled, not deleted.** With a `Resource.Actions` named `sdk.Cancel`, the Core asks for the reason, and for what to do with a repetition, and sends `why` and `ends`. Give the record a status with `Aside`: the screens never offer it as a choice, and leave it out of the progress. Keep the hours and the history, let the person open it again, and publish `sdk.TopicCancelled`.
- **Search only what the person reads.** `Search` puts the records in the search of the top bar. It runs as the person, in a read-only transaction, for 3 seconds at most. Do not find a record by a name that they may not see, because the answer alone would tell them that it exists. `SearchTexts` does the same inside the texts, and gives the part that it found. With many long texts, keep their words in a column, as `sdk.InWords` explains. The Core already searches the comments.
- **Files come with `Resource.Files`.** The Core receives them, checks them for viruses, and keeps them outside the server: a module never sees one. Say who may add files to a record (`Keeps`), and, when it makes sense, which records inside it (`Inside`) and which ones of a client (`OfClient`) have files that appear on those pages too. It needs `Briefs`, which the Core asks, as the person, before it shows any file. An attachment is not a register, so it has no custom fields.
- **What the team approves has a `Resource.Review`.** The Core keeps the versions, the comments on a point of an image, and the decisions, and draws the page where the team reviews. A version that somebody sent never changes, and nobody deletes a decision. Say who reviews each record (`Of`), keep its situation for your lists when the Core tells you (`Moved`), and list what waits for a person (`Waiting`). It needs `Briefs`, `Talk`, and `Files`, and there `Files.Keeps` returns nothing, because only a new version brings other files. In the form, the fields `reviewers` and `needs_all` have these names, so that the page asks for the second one only when there is more than one reviewer. [`modules/approvals`](../modules/approvals) is the model.
- **The client answers too when the review has a `Client`.** After the team approved a version, someone sends it to contacts of the client, who approve or ask for a change in the portal, or by a link and a code. The Core has the pages, the links, the conversation, and the answers, which nobody changes. Say who the record is for (`Reviewing.Client`), keep `ReviewState.ShownTo` when the Core tells you, and do not let the record go to another client from then on. `Read` runs as the contact, whose actor is `client_user` or `guest_token`: add a policy for both that shows a record only while its mark is `core.rls_party_id()`, and close your other tables to them. It gives a title and where the record goes, and never a person, an amount, or hours. `Tx.InPortal` says whether the agency opened the area. [`modules/approvals/review.go`](../modules/approvals/review.go) is the model.
- **Records reach the Client Portal with a `Resource.Portal`.** The Core has the pages, the button that shows a record, the conversation with the client, and the files. Everything starts internal, and only a person shows a record, to one client. When `PortalQuery.IDs` has something, `List` returns only those among them that the contact sees. `List` and `Open` run as the contact: `core.rls_actor()` is `client_user`, `core.rls_party_id()` is the client, and `Tx.WholeAgency` is refused there. So your policies decide what is theirs: add one for that actor to the tables that a client reads, and to no other, which checks the mark of the record and of whatever it is inside of. A client reads one of four situations (`PortalState`), and never a status, a person, or hours. Only a document has amounts. [`sdk/portal.go`](../sdk/portal.go) lists the texts, and [`modules/projects/portal.go`](../modules/projects/portal.go) is the model.
- **A document that people sign reaches the portal with `Portal.Papers`.** It needs a `Paper` with `Signing`. `Open` returns what both sides agreed on: `Table`, `Facts`, and `Past`, which are the only amounts of the portal. `PortalItem.Waits` names the documents without all their signatures, and `Paper` the ones to download: the Core adds the files, the page to sign, and the conversation, which also has whoever writes by a link. Leave out everything that only the agency knows, such as a reason or a person. If some people may not see the amounts, say so in `Portal.Sees`, because the client writes about them. `Tx.TellClient` tells the client that the amount changed, or that the document ends soon, and `Tx.ClientsHear` whether the agency wants that. [`modules/contracts/portal.go`](../modules/contracts/portal.go) is the model.
- **Records of your module show on the page of another kind** when you name it in `Resource.Beside`, such as `projects.task`. You receive its key and ID in `ListQuery.With` and in `Target.With`, and find out more about it with `Tx.Others`, which returns only what the person sees. Never read the tables of the other module.
- **An amount goes in a `FieldMoney`.** The agency may charge in many currencies, so the field asks first for the currency and then for the number, and asks nothing when there is only one. Its value is a text such as `1500.50 EUR`, which `sdk.ReadMoney` reads. Give it `Terms.Currencies`, with the one that the record already has, and keep the currency beside every amount. Nothing converts one to another: `sdk.AddUp` gives one total for each currency, and a list shows both. Count what your records have in each one in `Resource.CurrenciesUsed`, which the agency reads before it takes a currency away.
- **A price goes in a `FieldDeal`.** It has the services, how each one is charged, and the installments, and [`sdk/billing.go`](../sdk/billing.go) calculates every charge from it, so never add them up yourself. Offer the catalog with `Tx.Services` only to who may see the prices of the record, start with `Tx.Terms`, and keep a copy of what was chosen: a change to the catalog never reaches a record that exists. With `Resource.ServicesUsed`, the catalog says how many of your records have each service. Show the charges in a `PanelTable`. When the files of a record say what its page hides, such as a signed contract, set `Files.Sees`. [`modules/contracts`](../modules/contracts) is the model.
- **The text of a document comes with `Resource.Paper`.** The Core has the editor, the versions, who signs, the letterhead of the agency, and the PDF. Say who may read the text (`Sees`), between whom it is (`About`), and which fields it may take from the record. A field without a value is missing and stops the document, unless `Unused` says why this record has none. Use `Tx.Text`, `Tx.Date`, and `Tx.Amount` for the values, because they stay in the document. A template keeps its text in a `FieldPaper`, and `Tx.Write` gives it to a new record. A record about somebody who is not a client yet uses `Tx.AddLead`. Never bring a legal text with the module: each agency writes its own.
- **A change that needs answers first is an `sdk.Ask`,** such as the end of a contract, which needs a date and a reason. Name it in `Resource.Asks`, and say in `Record.Turns` when a person may start it. The Core shows its fields in a drawer, and `Look` returns what the answers would do, before anybody saves them. `Look` writes nothing, and `Run` has to check the same rules again, because the record may have changed. Return `ErrNotFound` from `Form` while the record does not allow the change. What waits for a decision goes in `Record.Banners`, and a question whose answer is all that somebody wants goes in the page with a `PanelAsk`. [`sdk/ask.go`](../sdk/ask.go) explains each part.
- **People sign a document when its `Paper` has a `Signing`.** The Core draws the final PDF once, keeps it with its fingerprint, and shows with the text who signed, who refused, and the signed file. `Signing.History` names the tab with what happened to each version. Say in `Steps` what may happen now, hold the record in `Lock`, and keep the new state in `Done`, which runs in the same transaction. Return `Paper.Version` with the version that people sign, and the Core shows it as it was closed. **From the first signature on nothing changes:** refuse, in your forms and in your database, every change to what was signed, and never offer `SignReopen` again. Ask `Tx.MayRelease` before you delete such a record, and call `Tx.ReleaseSigned` when you do. A country adds places to sign with `Country.SignPlaces`. **To let people sign by a link of their own, set `Send` with a permission of your module and `Hears` with who hears of it.** The Core then has the links, the e-mails, the page, and the proof, and your `Steps` also returns those of `sdk.SignSteps` while a version waits. `Signed.ByLink` says that the person did it, so your history shows their name and not that of the team. [`sdk/signing.go`](../sdk/signing.go) explains each part, and [`modules/contracts/signing.go`](../modules/contracts/signing.go) is the model.
- **Records that exist only on the page of another one have `Resource.Inside`,** such as the addenda of a contract. They have no list, no place on the menu, and no custom fields. A `Turn` opens them, and `Record.Parent` leads back. A form that changes a price in force uses `DealForm.Changes` with `Resource.Look`. `Record.Locked` closes a record that nobody may change anymore, and `Record.Stays` one that nobody may delete: refuse both in the module too, because the page only hides the buttons.
- **Two lists share a place on the menu with `Resource.Under`,** such as the accounts and the entries of the finances. Name the kind whose place it is. The page then has the name of your module, and a tab for each list that the person may read. When the names of a `ListEditor` belong to parts with a meaning, `ListEditor.Groups` shows each part with its explanation, and `Save` receives the one of a new name in `ListItem.Group`. A name never changes its group. `ListEditor.Optional` lets the list be empty, for an agency that does not use it.
- **Work that another module sold comes with `Resource.Works`.** `Place` creates your record from an `sdk.Order`, which has services and dates and never an amount, and `Templates`, `OfClient`, `States`, and `Exist` answer what the other module asks. It uses them with `Tx.Works("projects.project")`, which is nil while your module is off, so it has to work without it. `Resource.Tells` puts panels on the page of the other record: whoever sees that page reads them, also without the permission to read yours, so they never say an amount. It is a list, one for each kind of page. A kind that no service brings, such as a single task, leaves `Templates` out.
- **Private notes and checklists come from the SDK.** `sdk.Notebook` and `sdk.Checklists` read and change them in the tables `notes`, `checklists`, and `checklist_items` of your schema, whose columns are in [`0007_page.sql`](../modules/contracts/migrations/0007_page.sql). Show them in a `PanelNotes` and a `PanelChecklists`, and check in each action that the person sees the record, or may change it. Only the author reads a note, which your policy enforces, and nothing about one goes to the history. [`modules/contracts/tasks.go`](../modules/contracts/tasks.go) is the model.
- **A page with the sums of your records is a `Resource.Overview`.** Say who `Sees` it, because for the others its address answers 404, and return the numbers in `Read`: the Core draws them. Amounts of two currencies are never added. `First` makes the page the first one of the module in the menu, for a permission. `Sums.Choices` are what the person chooses, such as a month, and their values come back in the `SumsQuery`: they come from an address, so ignore what you do not know. `Sums.Says` has sentences, and a `Statement` is a sum with its lines, which have to add up to the last one. A `Go` leads to a list with filters: never show a link to records that the person does not see. In a change to many records, `Bulk.Look` shows each value before and after, and `Each` refuses, with a `Refusal`, what needs a decision about one record.
- **What a bank says of your records is a `Resource.Statement`.** The Core reads the file in the browser and draws the page. Your module gets only the lines: say in `Read` what each one is, with a suggestion and the reason for it, and do in `Save` only what the person answered. `Save` gets the ID of the statement, so the same request sent twice counts once. `Undo` takes it back, except for what somebody changed since. Say who `Sees` it, because a statement shows more than a list does.
- **A rule starts off, unless its silence costs money.** `Rule.On` turns it on from the start, so use it only for a date that somebody loses for not knowing. `Once` tells of a record one time, `RuleDays.Calendar` counts every day and not only those with work, and the role `sdk.RuleOwners` is for the owners of the agency.
- **A form that takes a percentage from an index has a `FieldIndex`.** Ask `Tx.Indices` which ones the agency may search, and find yours with `IndexAbout.Knows`. Put in `Spans` the months that the record needs, and the Core draws the button, asks, and fills in the fields `percent` and `source`. When the form comes back, calculate again with `Tx.IndexRun` before you keep the months: it asks nothing outside. When `Missing` is not empty, there is no percentage yet. Without a Country Pack that knows indices there is no button, so the person has to be able to type the number. [`modules/contracts/indices.go`](../modules/contracts/indices.go) is the model.
- **A module about a country is a Country Pack.** Its `kind` is `country_pack`, its schema is `pack_<id>`, and it implements `sdk.CountryPack`: how the documents and the postal code are written and checked, the regions, and the names of the column in a spreadsheet. The Core uses it in the form of clients, in imports, and as kinds of custom fields. [`sdk/country.go`](../sdk/country.go) lists the texts that each number needs, and [`modules/brazil`](../modules/brazil) is the model. A module never reaches the network: to look a number up, describe the address and read the answer in `sdk.Lookup`, and the Core asks, when someone presses the button. Never give a `Lookup` to the document of a person. `IdentityCard` names a second number that contracts may show about a person, such as the RG in Brazil, which nobody checks. `Deals` has what is usual in the contracts of the country: its currency, the fine, the interest, and what to know before using another currency. `Indices` has the price indices of the country, such as those of the inflation: describe the address of the months and read the answer, leave out a month without a number, and never give it a zero. `Unsaid` warns about something that a document should say before people sign it, and `Laws` lists the warnings in the settings of the module. None of them stops anybody. The holidays of the whole country go in `Holidays`, each with a function that gives its dates in a year. One that depends on the agency, such as Carnival in Brazil, is `Optional` and starts off.

The SDK has much more than the example uses: boards, filters, changes to many records, import, checklists, comments, hours, templates, and workflows. [`modules/projects`](../modules/projects) uses all of it, and the comments of [`sdk/resource.go`](../sdk/resource.go) explain each part.

## 5. The seven gates

`make certify` checks every module of `modules.yaml` and the example, and CI does it in each pull request. With `MODULE=meetings` it checks only that one. It needs the PostgreSQL of the local development, where it creates a database for each module and deletes it at the end.

| Gate | What it refuses |
| --- | --- |
| 1. `contract` | A `module.json` that does not match the code, a missing dependency, a license that the Core does not accept, a form that does not save its own values, a list or a search that does not show a new record, a list or a file that ignores the custom fields, a tab of a client that shows the records of another one, files that whoever may change a record cannot add, unless it has a `Review` |
| 2. `again` | A module that fails when it starts, migrates, or is turned on for the second time |
| 3. `database` | Anything outside of its own schema, a table of the Core that is closed to modules, a grant to anyone but `erp_app`, a table without forced Row-Level Security, a view or a function that reads as the owner, `FLOAT` columns, imports out of the list |
| 4. `isolation` | A record that shows to another agency, or to a colleague whose data scope does not reach it, in any list, search, page, export, or action |
| 5. `portal` | A new record that shows to a client or to a guest, and any change in a Portal Preview |
| 6. `texts` | A missing language, a missing text, a fixed text |
| 7. `design` | Files of screens, HTML, and icons or tones that the Core does not have |

Gates 4 and 5 create a record through the form of the module and then look for it as everyone who must not find it. The answer has to be the same as for a record that does not exist.

### What the gates do not prove

- **They do not protect you from someone who means harm.** A module is code of the same program, and could avoid what the gates look for. Read a module before you add it.
- **The role of the module covers what it does while it runs, and not its migrations,** which run as the owner of every table. There only gate 3 stands between a module and the Core.
- **They do not know your rules.** Test them as `modules/projects` does, in `tests/feature`.
- **They create one simple record of each kind.** Lines inside a record, templates, imports, events, rules, and work that runs by itself need tests of their own.
- **Gate 5 proves that nothing internal leaks to the Client Portal, and not that what the agency shows arrives.** A module with a `Resource.Portal` or a `Review.Client` needs its own test of that, such as [`tests/feature/portal_work_test.go`](../tests/feature/portal_work_test.go).
- **Widgets of modules (`ui_mode: hybrid`) do not exist yet.** Gate 7 refuses them.

## 6. Contribute it

Read [`CONTRIBUTING.md`](../CONTRIBUTING.md) and [`GOVERNANCE.md`](../GOVERNANCE.md). Core MKT is proprietary, so a module needs written permission of the owner, also to run it with the Core. Its license is `LicenseRef-Core-MKT`, or a permissive one such as `MIT`. One such as the GPL is refused, because the module and the Core become one program. The names in the code, the comments, and the commits are in English.
