# Como criar um módulo

*[In English](./modules.md)*

Um módulo acrescenta uma parte ao Core MKT, como projetos ou financeiro: as tabelas, os registros e o que cada pessoa pode fazer com eles. É código Go que passa a fazer parte do mesmo programa. Este guia acompanha o [`modules/example`](../modules/example), um módulo pequeno que funciona e que você pode copiar.

Um aplicativo que só troca dados com o Core MKT, em qualquer linguagem e com qualquer licença, não é um módulo: ele vai usar a API pública (ADR-06), que ainda não existe.

## 1. O que é do módulo e o que é do Core

| O módulo | O Core |
| --- | --- |
| Tabelas em um schema só dele, `mod_<id>` | Cria o schema, roda as migrations e separa as agências |
| Quais registros existem e quais são os campos | Desenha a lista, a página e o formulário. Um módulo não tem React nem rotas |
| Quais permissões existem | Mostra nas funções da equipe e confere em cada pedido |
| Textos em inglês e em português | Mostra a cada pessoa os do idioma dela |
| As regras do negócio | Sessões, transações, auditoria, avisos, comentários, horas, arquivos, tags, campos personalizados |

O código de um módulo importa o pacote `sdk/` e uma lista curta de pacotes do Go. Ele nunca importa `internal/`, nunca abre uma conexão e nunca acessa a rede.

## 2. Comece pelo exemplo

Você precisa do [ambiente local](../README.md#local-development) funcionando. Neste guia, o módulo novo é `meetings`:

```bash
cp -r modules/example modules/meetings
grep -rl example modules/meetings | xargs sed -i 's/example/meetings/g'   # No Mac: sed -i ''
```

Acrescente o módulo no [`modules.yaml`](../modules.yaml):

```yaml
    - id: meetings
      source: ./modules/meetings
      version: 0.1.0
```

Depois compile, certifique e crie as tabelas:

```bash
go generate ./bootstrap
make certify MODULE=meetings
make migrate
```

Inicie o sistema. O módulo começa desligado em todas as agências, até um proprietário ligar em **Configurações, Módulos**. A partir daí, os registros aparecem no menu.

Um módulo de outro repositório tem o caminho do pacote Go em `source`, depois de um `go get`. O pacote precisa de uma função `New() sdk.Module`.

## 3. Os arquivos

**`module.json`** diz o que o módulo é. O `id` também dá nome ao schema e começa cada permissão, texto e endereço. `core_sdk_version` é a versão do SDK para a qual ele foi escrito (`sdk.Version`). Até a 1.0.0, um módulo só roda na mesma versão menor: um escrito para a 0.9.0 precisa de uma versão nova dele para a 0.10.0.

**`migrations/`** tem as tabelas. Uma migration que já saiu em uma versão nunca mais muda: uma correção é uma migration nova, no fim de `Migrations()`. Toda tabela precisa de:

- `tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE`.
- `ENABLE` e `FORCE ROW LEVEL SECURITY`.
- Policies e permissões `TO erp_app`, e para mais ninguém, que dizem quem vê o quê dentro de uma agência. O `erp:migrate` dá o mesmo ao papel do módulo no banco. `core.rls_in_scope(cliente, autor, pessoas)` dá ao escopo de dados de uma função o mesmo significado em todos os módulos.

**`lang/en.json` e `lang/pt-BR.json`** têm todos os textos. Uma tela nunca tem texto fixo: o campo recebe a chave, como `meetings.idea.name`. `Resource.TextKeys` lista o que o Core pede, e o sistema não inicia enquanto faltar um.

**`example.go`** monta o módulo, e `Resources()` descreve os registros.

**`ideas.go`** tem as funções dos registros: `List`, `Show`, `Form`, `Save`, `SetStatus`, `Delete`, `Search` e `SearchTexts`. Cada uma recebe um `sdk.Tx`, que já está dentro da transação de quem pediu.

## 4. Regras que evitam problemas

- **O que a pessoa não vê não existe.** Responda `sdk.ErrNotFound`, e nunca "você não pode". As policies das tabelas fazem quase todo esse trabalho: a consulta simplesmente não encontra a linha.
- **Trave antes de mudar** (`SELECT ... FOR UPDATE`) e compare o que está lá com o que a pessoa via. O `setStatus` do exemplo mostra como, com `sdk.Changed`.
- **Escreva só nas suas tabelas.** Os seus comandos rodam com um papel do PostgreSQL que é do módulo, como `erp_mod_meetings`, e o banco recusa todo o resto, com `sdk.ErrOutOfScope`. Nunca faça join com tabelas de outro módulo.
- **Do Core, leia pouco.** O papel lê `core.tenants`, `memberships`, `roles`, `parties`, `party_roles`, `party_relationships`, `party_assignments` e os nomes em `core.users`, sempre como a pessoa que pediu. Senhas, sessões, segredos, e-mails da equipe, comentários e horas são fechados. O que você precisa de lá, ou precisa mudar, passa pelo `sdk.Tx`: pessoas, tags, códigos, avisos e horas. Travar uma linha do Core (`FOR UPDATE`) conta como mudança.
- **Dinheiro é `BIGINT`** na menor unidade, com a moeda. Nunca `FLOAT`. O que já foi faturado nunca é apagado: a correção é um lançamento novo.
- **Uma aprovação é um registro próprio**, que ninguém altera, com uma cópia do que foi aprovado.
- **`WholeAgency` alcança o que a pessoa não vê.** Use para decidir, e nunca mostre o que ele lê.
- **IDs vêm de `sdk.NewID`,** datas sem hora são `DATE`, e uma lista longa vai de página em página a partir do último registro, como no exemplo.
- **Conte dias com `Tx.Calendar`.** Ele tem os dias da semana com trabalho e os feriados da agência: `Later`, `Earlier`, `Workday` e `Works` fazem a conta. Nunca suponha um fim de semana, porque cada agência escolhe os seus dias. A tabela de feriados é fechada aos módulos.
- **A ficha do cliente tem uma aba para os seus registros** quando você liga `Resource.OfClient`. O Core desenha a aba, com a mesma lista, os mesmos filtros e as mesmas visões, para quem pode ler os registros e enquanto o módulo estiver ligado. Ele envia o ID do cliente em `ListQuery.With["client"]`, e `List`, `Matching` e `Board` devolvem só os registros daquele cliente. Em um registro novo, `Form` o recebe em `Target.With["client"]`, para já deixar o cliente escolhido. O Core já conferiu que a pessoa vê o cliente. `Resource.OfPerson` faz o mesmo na ficha de alguém da equipe, com o ID do vínculo dela em `ListQuery.With["person"]`: devolva os registros em que essa pessoa trabalha, e ainda só os que quem olha pode ler.
- **Tudo o que alguém cadastra tem campos personalizados.** A agência os cria nas configurações, e cada tipo de registro do seu módulo já nasce com eles: o Core guarda os valores e os põe no formulário, na página, na lista, nos filtros, na importação e na exportação. A sua parte é pequena. Chame `sdk.Where.Narrow` em `List`, `Board` e `Matching`. Ponha o ID de cada registro em `sdk.Table.IDs` e em `sdk.DocumentPart.ID` do que você exporta. Chame `Tx.CopyFields` onde criar um registro a partir de outro, fora do `Save`. Por isso, faça de cada coisa que as pessoas cadastram um `sdk.Resource` próprio, e não uma lista dentro de outro registro. O texto `fields_example` do tipo, que é opcional, sugere o que criar.
- **Dê nome ao trabalho novo em `notice_new`.** Um tipo de registro que avisa `NoticeAssigned` precisa deste texto, como "2 tarefas novas", porque o e-mail sobre ele o usa sozinho.
- **Diga o que aconteceu com `Tx.Publish`,** na transação da mudança, para cada `sdk.Topic` de `Resource.Topics`. Mande IDs, datas e valores de lista, e nunca um nome ou um texto. Um evento tem versão: um detalhe novo pode entrar, mas um que sai ou muda de sentido pede a versão seguinte. Ninguém os escuta ainda, e as automações da agência vão escutar. Um `sdk.Bulk` com `Version` é o que elas poderão fazer com um registro, então não dê uma ao que não tem volta.
- **Uma regra de `Resource.Rules` só encontra os registros.** O Core escolhe a hora, deixa de fora quem não vê o registro, não repete nada e tem a tela. `Find` olha a agência inteira e devolve outro `Mark` quando o mesmo registro volta a ser novidade, como um prazo novo.
- **O que ninguém vai terminar se cancela, não se exclui.** Com uma `Resource.Actions` de nome `sdk.Cancel`, o Core pergunta o motivo e o que fazer com a repetição, e manda `why` e `ends`. Dê ao registro um status com `Aside`: as telas nunca o oferecem como escolha e o deixam fora do progresso. Mantenha as horas e o histórico, deixe a pessoa reabrir e publique `sdk.TopicCancelled`.
- **Busque só no que a pessoa lê.** `Search` põe os registros na busca da barra do topo. Ela roda como a pessoa, em uma transação só de leitura e por no máximo 3 segundos. Não encontre um registro por um nome que ela não pode ver, porque a resposta sozinha já diria que ele existe. `SearchTexts` faz o mesmo dentro dos textos e devolve o trecho encontrado. Com muitos textos longos, guarde as palavras deles em uma coluna, como `sdk.InWords` explica. Os comentários o Core já procura.
- **Os arquivos vêm com `Resource.Files`.** O Core os recebe, passa no antivírus e guarda fora do servidor: um módulo nunca vê um arquivo. Diga quem pode acrescentar arquivos a um registro (`Keeps`) e, quando fizer sentido, quais registros dentro dele (`Inside`) e quais de um cliente (`OfClient`) têm arquivos que também aparecem nessas páginas. Precisa de `Briefs`, que o Core pergunta, como a pessoa, antes de mostrar qualquer arquivo. Um anexo não é um cadastro, então não tem campos personalizados.
- **O que a equipe aprova tem um `Resource.Review`.** O Core guarda as versões, os comentários em um ponto da imagem e as decisões, e desenha a página em que a equipe revisa. Uma versão enviada nunca muda, e ninguém exclui uma decisão. Diga quem revisa cada registro (`Of`), guarde a situação dele para as suas listas quando o Core avisar (`Moved`) e liste o que espera uma pessoa (`Waiting`). Ele precisa de `Briefs`, `Talk` e `Files`, e ali `Files.Keeps` não devolve nada, porque só uma versão nova traz outros arquivos. No formulário, os campos `reviewers` e `needs_all` têm esses nomes, para que a página só pergunte o segundo quando há mais de uma pessoa revisando. O modelo é o [`modules/approvals`](../modules/approvals).
- **O cliente também responde quando a revisão tem um `Client`.** Depois que a equipe aprovou uma versão, alguém a envia a contatos do cliente, que aprovam ou pedem alteração no portal, ou por um link e um código. O Core tem as páginas, os links, a conversa e as respostas, que ninguém muda. Diga de quem é o registro (`Reviewing.Client`), guarde `ReviewState.ShownTo` quando o Core avisar e não deixe o registro passar a outro cliente a partir daí. `Read` roda como o contato, cujo ator é `client_user` ou `guest_token`: crie uma política para os dois, que mostre um registro só enquanto a marca dele for `core.rls_party_id()`, e feche as suas outras tabelas para eles. Ele devolve um título e para onde o registro vai, e nunca uma pessoa, um valor ou horas. `Tx.InPortal` diz se a agência abriu a área. O modelo é o [`modules/approvals/review.go`](../modules/approvals/review.go).
- **Os registros chegam ao Portal do Cliente com um `Resource.Portal`.** O Core tem as páginas, o botão que mostra um registro, a conversa com o cliente e os arquivos. Tudo nasce interno, e só uma pessoa mostra um registro, a um cliente. Quando `PortalQuery.IDs` tem algo, `List` devolve só os que o contato vê entre eles. `List` e `Open` rodam como o contato: `core.rls_actor()` é `client_user`, `core.rls_party_id()` é o cliente, e ali `Tx.WholeAgency` é recusado. Então são as suas políticas que decidem o que é dele: crie uma para esse ator nas tabelas que o cliente lê, e em nenhuma outra, que confira a marca do registro e a de tudo em que ele está dentro. O cliente lê uma de quatro situações (`PortalState`), e nunca um status, uma pessoa ou horas. Só um documento tem valores. O [`sdk/portal.go`](../sdk/portal.go) lista os textos, e o modelo é o [`modules/projects/portal.go`](../modules/projects/portal.go).
- **Um documento que pessoas assinam chega ao portal com `Portal.Papers`.** Ele precisa de um `Paper` com `Signing`. `Open` devolve o que os dois lados combinaram: `Table`, `Facts` e `Past`, que têm os únicos valores do portal. `PortalItem.Waits` diz os documentos em que falta assinatura, e `Paper` os que dá para baixar: o Core põe os arquivos, a página de assinar e a conversa, que inclui quem escreve por um link. Deixe de fora tudo o que só a agência sabe, como um motivo ou uma pessoa. Se há quem não possa ver os valores, diga em `Portal.Sees`, porque o cliente escreve sobre eles. `Tx.TellClient` avisa o cliente que o valor mudou ou que o documento acaba logo, e `Tx.ClientsHear` diz se a agência quer esse aviso. O modelo é o [`modules/contracts/portal.go`](../modules/contracts/portal.go).
- **Os registros do seu módulo aparecem na página de outro tipo** quando você o cita em `Resource.Beside`, como `projects.task`. A chave e o ID dele chegam em `ListQuery.With` e em `Target.With`, e `Tx.Others` diz mais sobre ele, só com o que a pessoa vê. Nunca leia as tabelas do outro módulo.
- **Um valor vai em um `FieldMoney`.** A agência pode cobrar em várias moedas, então o campo pergunta primeiro a moeda e depois o número, e não pergunta nada quando só há uma. O valor dele é um texto como `1500.50 EUR`, que `sdk.ReadMoney` lê. Passe `Terms.Currencies`, com a que o registro já tem, e guarde a moeda ao lado de cada valor. Nada converte uma na outra: `sdk.AddUp` dá um total para cada moeda, e uma lista mostra os dois. Conte o que os seus registros têm em cada uma em `Resource.CurrenciesUsed`, que a agência lê antes de tirar uma moeda.
- **Um preço vai em um `FieldDeal`.** Ele tem os serviços, a forma de cobrar cada um e as parcelas, e [`sdk/billing.go`](../sdk/billing.go) calcula cada cobrança a partir dele, então nunca faça essas somas por conta própria. Ofereça o catálogo com `Tx.Services` só a quem pode ver os preços do registro, comece com `Tx.Terms` e guarde uma cópia do que foi escolhido: uma mudança no catálogo nunca chega a um registro que já existe. Com `Resource.ServicesUsed`, o catálogo diz quantos dos seus registros têm cada serviço. Mostre as cobranças em um `PanelTable`. Quando os arquivos de um registro dizem o que a página dele esconde, como um contrato assinado, use `Files.Sees`. [`modules/contracts`](../modules/contracts) é o exemplo.
- **O texto de um documento vem com `Resource.Paper`.** O Core tem o editor, as versões, quem assina, o papel timbrado da agência e o PDF. Diga quem pode ler o texto (`Sees`), entre quem ele é (`About`) e quais campos ele pode tirar do registro. Um campo sem valor está faltando e impede o documento, a menos que `Unused` diga por que este registro não tem um. Use `Tx.Text`, `Tx.Date` e `Tx.Amount` para os valores, porque eles ficam no documento. Um modelo guarda o texto em um `FieldPaper`, e `Tx.Write` o entrega a um registro novo. Um registro sobre alguém que ainda não é cliente usa `Tx.AddLead`. Nunca traga um texto jurídico com o módulo: cada agência escreve o seu.
- **Uma mudança que precisa de respostas antes é um `sdk.Ask`,** como o fim de um contrato, que precisa de uma data e de um motivo. Cite-a em `Resource.Asks` e diga em `Record.Turns` quando a pessoa pode começá-la. O Core mostra os campos em um painel lateral, e `Look` devolve o que as respostas mudariam, antes de alguém salvar. `Look` não grava nada, e `Run` precisa conferir as mesmas regras de novo, porque o registro pode ter mudado. Devolva `ErrNotFound` em `Form` enquanto o registro não permite a mudança. O que espera uma decisão vai em `Record.Banners`, e uma pergunta cuja resposta é tudo o que a pessoa quer fica na página, com um `PanelAsk`. O [`sdk/ask.go`](../sdk/ask.go) explica cada parte.
- **As pessoas assinam um documento quando o `Paper` dele tem um `Signing`.** O Core gera o PDF final uma vez, guarda esse arquivo com a marca dele e mostra junto do texto quem assinou, quem recusou e o arquivo assinado. `Signing.History` diz em que aba fica o que aconteceu com cada versão. Diga em `Steps` o que pode acontecer agora, segure o registro em `Lock` e guarde o novo estado em `Done`, que roda na mesma transação. Devolva em `Paper.Version` a versão que as pessoas assinam, e o Core mostra o que foi fechado. **Da primeira assinatura em diante nada muda:** recuse, nos formulários e no banco do módulo, toda mudança no que foi assinado, e nunca mais ofereça `SignReopen`. Pergunte a `Tx.MayRelease` antes de excluir um registro desses, e chame `Tx.ReleaseSigned` ao excluir. Um país acrescenta lugares para assinar com `Country.SignPlaces`. **Para deixar as pessoas assinarem por um link só delas, preencha `Send` com uma permissão do seu módulo e `Hears` com quem ouve o que elas fizeram.** O Core então tem os links, os e-mails, a página e a prova, e o seu `Steps` também devolve os de `sdk.SignSteps` enquanto uma versão espera. `Signed.ByLink` diz que foi a própria pessoa, então o seu histórico mostra o nome dela e não o da equipe. [`sdk/signing.go`](../sdk/signing.go) explica cada parte, e [`modules/contracts/signing.go`](../modules/contracts/signing.go) é o modelo.
- **O que um cliente pode ler de um registro é `Resource.ForClient`.** Ela devolve um `sdk.Document`, e o Core gera o PDF. Dê o texto do botão em `Record.ForClient`, e deixe vazio enquanto não há o que mandar. Não coloque nada da equipe nele: o Core não acrescenta campos personalizados e não envia nada. Para um texto curto, que a pessoa copia e manda por conta própria, use um painel do tipo `PanelCopy`.
- **Registros que só existem na página de outro têm `Resource.Inside`,** como os aditivos de um contrato. Eles não têm lista, lugar no menu nem campos personalizados. Um `Turn` os abre, e `Record.Parent` leva de volta. Um formulário que muda um preço em vigor usa `DealForm.Changes` com `Resource.Look`. `Record.Locked` fecha um registro que ninguém mais pode alterar, e `Record.Stays` um que ninguém pode excluir: recuse os dois no módulo também, porque a página só esconde os botões.
- **Duas listas dividem um lugar do menu com `Resource.Under`,** como as contas e os lançamentos do financeiro. Diga o tipo de registro que é dono do lugar. A página fica com o nome do seu módulo e uma aba para cada lista que a pessoa pode ler. Quando os nomes de um `ListEditor` pertencem a partes com um significado, `ListEditor.Groups` mostra cada parte com a sua explicação, e `Save` recebe a de um nome novo em `ListItem.Group`. Um nome nunca muda de grupo. `ListEditor.Optional` deixa a lista ficar vazia, para a agência que não a usa. Um nome pode ter um ícone em `ListItem.Icon`. Para um canal, `sdk.ChannelIcon` o encontra pelo nome ou pelo ID, e `Amount.Icon`, `Cell.Icon`, `Option.Icon`, `Row.WithinIcon` e `ClientBrief.Icon` o mostram ao lado do nome nas outras telas.
- **O trabalho que outro módulo vendeu vem com `Resource.Works`.** `Place` cria o seu registro a partir de um `sdk.Order`, que tem serviços e datas e nunca um valor, e `Templates`, `OfClient`, `States` e `Exist` respondem ao que o outro módulo pergunta. Ele os usa com `Tx.Works("projects.project")`, que é nil enquanto o seu módulo está desligado, então precisa funcionar sem ele. `Resource.Tells` põe painéis na página do outro registro: quem vê aquela página os lê, mesmo sem a permissão de ler os seus, então eles nunca dizem um valor. É uma lista, com um item para cada tipo de página. Um tipo que nenhum serviço traz, como uma tarefa sozinha, fica sem `Templates`.
- **Notas privadas e checklists vêm do SDK.** `sdk.Notebook` e `sdk.Checklists` leem e mudam tudo nas tabelas `notes`, `checklists` e `checklist_items` do seu schema, com as colunas de [`0007_page.sql`](../modules/contracts/migrations/0007_page.sql). Mostre em um `PanelNotes` e em um `PanelChecklists`, e confira em cada ação se a pessoa vê o registro, ou se pode mudá-lo. Só quem escreveu lê uma nota, o que a sua política garante, e nada sobre ela vai para o histórico. O modelo é [`modules/contracts/tasks.go`](../modules/contracts/tasks.go).
- **Uma página com as somas dos seus registros é um `Resource.Overview`.** Diga quem a vê em `Sees`, porque para os outros o endereço responde 404, e devolva os números em `Read`: o Core os desenha. Valores de duas moedas nunca se somam. `First` faz dela a primeira página do módulo no menu, para uma permissão. `Sums.Choices` são o que a pessoa escolhe, como um mês, e os valores voltam no `SumsQuery`: eles vêm de um endereço, então ignore o que não conhece. `Sums.Says` tem frases, e um `Statement` é uma conta com as suas linhas, que têm de dar a última. Um `Go` leva a uma lista com filtros: nunca mostre um link para registros que a pessoa não vê. Em uma mudança em vários registros, `Bulk.Look` mostra cada valor antes e depois, e `Each` recusa, com um `Refusal`, o que precisa de uma decisão sobre um registro só. `Waiting.Kind` leva a um registro de outro tipo do módulo.
- **O que um banco diz dos seus registros é um `Resource.Statement`.** O Core lê o arquivo no navegador e desenha a página. O seu módulo recebe só as linhas: diga em `Read` o que é cada uma, com uma sugestão e o motivo dela, e faça em `Save` só o que a pessoa respondeu. `Save` recebe o ID do extrato, então o mesmo pedido enviado duas vezes conta uma vez. `Undo` desfaz, menos o que alguém mudou depois. Diga quem o vê em `Sees`, porque um extrato mostra mais do que uma lista.
- **Uma regra nasce desligada, a menos que o silêncio dela custe dinheiro.** `Rule.On` a liga desde o início, então use só para uma data que alguém perde por não saber. `Once` avisa de um registro uma vez, `RuleDays.Calendar` conta todos os dias, e não só os de trabalho, e a função `sdk.RuleOwners` é a dos donos da agência.
- **Um formulário que tira um percentual de um índice tem um `FieldIndex`.** Pergunte a `Tx.Indices` quais a agência pode buscar e ache o seu com `IndexAbout.Knows`. Ponha em `Spans` os meses de que o registro precisa, e o Core desenha o botão, pergunta e preenche os campos `percent` e `source`. Quando o formulário voltar, calcule de novo com `Tx.IndexRun` antes de guardar os meses: ele não pergunta nada fora. Quando `Missing` não está vazio, ainda não existe percentual. Sem um Country Pack que conheça índices não há botão, então a pessoa precisa poder digitar o número. [`modules/contracts/indices.go`](../modules/contracts/indices.go) é o modelo.
- **Um módulo sobre um país é um Country Pack.** O `kind` dele é `country_pack`, o schema é `pack_<id>`, e ele implementa `sdk.CountryPack`: como os documentos e o código postal são escritos e conferidos, os estados e os nomes da coluna em uma planilha. O Core usa isso no cadastro de clientes, nas importações e como tipos de campo personalizado. O [`sdk/country.go`](../sdk/country.go) lista os textos de que cada número precisa, e o [`modules/brazil`](../modules/brazil) é o modelo. Um módulo nunca acessa a rede: para consultar um número, descreva o endereço e leia a resposta em `sdk.Lookup`, e o Core pergunta quando alguém toca no botão. Nunca dê um `Lookup` ao documento de uma pessoa. `IdentityCard` dá o nome de um segundo número que os contratos podem mostrar sobre uma pessoa, como o RG no Brasil, e que ninguém confere. `Indices` tem os índices de preços do país, como os da inflação: descreva o endereço dos meses e leia a resposta, deixe de fora um mês sem número e nunca o conte como zero. `Unsaid` avisa de algo que um documento deveria dizer antes de as pessoas assinarem, e `Laws` lista os avisos nas configurações do módulo. Nenhum deles impede alguém de continuar. Os feriados do país inteiro vão em `Holidays`, cada um com uma função que dá as suas datas em um ano. O que depende da agência, como o Carnaval no Brasil, é `Optional` e nasce desligado.

O SDK tem muito mais do que o exemplo usa: quadros, filtros, mudanças em vários registros, importação, checklists, comentários, horas, modelos e fluxos. O [`modules/projects`](../modules/projects) usa tudo isso, e os comentários de [`sdk/resource.go`](../sdk/resource.go) explicam cada parte.

## 5. Os sete portões

`make certify` confere todos os módulos do `modules.yaml` e o exemplo, e o CI faz isso em cada pull request. Com `MODULE=meetings`, confere só esse. Ele precisa do PostgreSQL do ambiente local, onde cria um banco para cada módulo e apaga no fim.

| Portão | O que ele recusa |
| --- | --- |
| 1. `contract` | `module.json` diferente do código, dependência que falta, licença que o Core não aceita, formulário que não salva os próprios valores, lista ou busca que não mostra um registro novo, lista ou arquivo que ignora os campos personalizados, aba de um cliente que mostra os registros de outro, arquivos que quem pode mudar um registro não consegue acrescentar, salvo se ele tiver um `Review` |
| 2. `again` | Módulo que falha ao iniciar, migrar ou ser ligado pela segunda vez |
| 3. `database` | Qualquer coisa fora do próprio schema, tabela do Core que é fechada aos módulos, permissão para alguém além da `erp_app`, tabela sem Row-Level Security forçado, view ou função que lê como dona das tabelas, colunas `FLOAT`, imports fora da lista |
| 4. `isolation` | Registro que aparece para outra agência, ou para um colega cujo escopo de dados não o alcança, em qualquer lista, busca, página, exportação ou ação |
| 5. `portal` | Registro novo que aparece para um cliente ou convidado, e qualquer mudança na Prévia do Portal |
| 6. `texts` | Idioma que falta, texto que falta, texto fixo |
| 7. `design` | Arquivos de tela, HTML, e ícones ou tons que o Core não tem |

Os portões 4 e 5 criam um registro pelo formulário do módulo e depois o procuram como cada pessoa que não pode encontrá-lo. A resposta precisa ser igual à de um registro que não existe.

### O que os portões não provam

- **Não protegem você de quem age de má-fé.** Um módulo é código do mesmo programa e poderia driblar o que os portões procuram. Leia um módulo antes de acrescentar.
- **O papel do módulo vale para o que ele faz enquanto roda, e não para as migrations dele,** que rodam como dona de todas as tabelas. Ali só o portão 3 fica entre um módulo e o Core.
- **Não conhecem as suas regras.** Teste cada uma como o `modules/projects` faz, em `tests/feature`.
- **Criam um registro simples de cada tipo.** Linhas dentro de um registro, modelos, importações, eventos, regras e trabalhos que rodam sozinhos precisam de testes próprios.
- **O portão 5 prova que nada interno vaza para o Portal do Cliente, e não que chega o que a agência mostra.** Um módulo com `Resource.Portal` ou `Review.Client` precisa de um teste próprio para isso, como o [`tests/feature/portal_work_test.go`](../tests/feature/portal_work_test.go).
- **Widgets de módulos (`ui_mode: hybrid`) ainda não existem.** O portão 7 recusa.

## 6. Contribuir com o módulo

Leia o [`CONTRIBUTING.md`](../CONTRIBUTING.md) e o [`GOVERNANCE.md`](../GOVERNANCE.md). O Core MKT é proprietário, então um módulo precisa de permissão por escrito do dono, também para rodar com o Core. A licença dele é `LicenseRef-Core-MKT` ou uma permissiva, como `MIT`. Uma como a GPL é recusada, porque o módulo e o Core viram um programa só. Os nomes no código, os comentários e os commits são em inglês.
