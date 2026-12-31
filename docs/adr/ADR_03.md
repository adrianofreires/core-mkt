# ADR-03: Contrato de Módulos, SDK e Build Docker (`modules.yaml`)

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-22
- **Scope:** Extensibility, Go Package Architecture, `sdk/`, Docker Build
- **Related ADRs:** ADR-01, ADR-02, ADR-04, ADR-05, ADR-06, ADR-07
- **Incorporated Amendments:** `EM-01`, `EM-02`, `EM-07`, `EM-09`, `EM-11`, `EM-12`, `EM-13`, `EM-14`, `EM-15`, `EM-17`, `EM-19`, `EM-21`, `EM-22`, `EM-23`, `EM-25`, `EM-26`, `EM-32`, `EM-36`, `EM-56`, `EM-57`, `EM-58`, `EM-59`, `EM-60`, `EM-61`, `EM-62`, `EM-63`, `EM-64`, `EM-65`, `EM-66`, `EM-67`, `EM-68`, `EM-69`, `EM-70`, `EM-72`, `EM-73`, `EM-74`, `EM-75`, `EM-76`, `EM-77`, `EM-78`, `EM-79`, `EM-81`, `EM-82`, `EM-83`, `EM-84`, `EM-86`, `EM-88`, `EM-90`, `EM-91`, `EM-96`, `EM-99`, `EM-102`, `EM-103`, `EM-104`, `EM-105`, `EM-106`, `EM-108`, `EM-109`, `EM-110`, `EM-111`, `EM-112`

## Context

O ERP usa Laravel Go (binário Go compilado estaticamente) e será aberto a contribuições no GitHub. Expor diretamente o registrador nativo de pacotes do framework para módulos de terceiros permitiria que plugins alterassem middlewares globais, criassem rotas sem isolamento de tenant ou injetassem HTML/CSS fora do Design System.

## Decisions

### 1. Três Níveis de Confiança para Extensões
| Categoria | Execução | Instalação | Acesso |
| --- | --- | --- | --- |
| **Módulo de Domínio** (Oficial, Comunidade, Country Pack) | Pacote Go compilado no binário via `sdk/` | `modules.yaml` + ativação por tenant | Apenas a API restrita do **ERP Module SDK** |
| **App / Integração Externa** | Processo independente via REST/OpenAPI + Webhooks | Cada agência no painel (sem rebuild Docker) | Escopos OAuth/API por tenant + eventos Outbox + *iframe sandbox* |
| **Driver de Infraestrutura** | Pacote nativo Laravel Go no bootstrap | Operador do servidor (DevOps) | E-mail, fila, cache, sessão, observabilidade e ações de Slack |

### 2. O ERP Module SDK como "Portão Único"
Apenas o `core/` conversa diretamente com o registrador irrestrito do Laravel Go. Todo módulo de domínio implementa o contrato público do `sdk/`, que impõe automaticamente:
- **Rotas:** declaradas nos escopos `agency` ou `portal`; o Core aplica prefixos (`host_scope`), autenticação, tenant/RLS, bloqueio em *Preview* e checagem de módulo ativo.
- **Banco de Dados:** migrations restritas ao schema `mod_<slug>` (ou `pack_<regiao>`) com RLS forçado.
- **Comunicação entre Módulos:** leitura síncrona apenas via interfaces públicas de serviço registradas no contexto (proibido `JOIN` SQL entre schemas); reação assíncrona via `core.outbox_events`.
- **Jobs, Listeners e Schedule:** envelopados para exigir `tenant_id`, reidratar RLS e pular tenants com o módulo desativado (**descarte limpo sem retry nem alerta de erro**, `EM-07`).
- **Feature Flags e Transparência:** namespace `<slug>.`, padrão fechado no portal, persistidos no `FeatureStore` multi-tenant do Core.
- **Canais em Tempo Real:** prefixo obrigatório de `tenant_id`, separação por escopo (`agency` vs. `portal` vs. `guest`) e bloqueio de presença no modo *Preview*.
- **Proibições:** módulos de domínio não podem alterar a pilha global de middlewares, interceptar logs globais nem servir views HTML livres fora do Shell Inertia.
- **Fail-Fast e Idempotência:** erros de contrato ou colisões impedem o boot; o registro do módulo precisa ser idempotente.

### 3. Contratos e Utilitários Opcionais do SDK
- **`IsPreview(ctx)` (`EM-07`):** permite que o módulo iniba contadores internos e eventos próprios de visualização durante o modo *Portal Preview*.
- **`AttachmentAuthorizer` (`EM-01`, `EM-26`):** consultado pelo Core antes de emitir URL pré-assinada (`private, no-store`, TTL curto), suportando todos os atores — inclusive **`actor_type = 'api_client'`** (`EM-26`). Valida módulo ativo, estado da entidade pai, `party_id`, `visibility`, `Data Scope`, `scan_status = 'clean'` e, em uploads multipart, **`core.tenant_quotas`** + tamanho máximo assinado na policy S3 antes de emitir a URL.
- **`GuestResourceResolver` (`EM-02`):** valida se um recurso ainda aceita `guest_token` e traduz o `resource_id` na rota/arquétipo do *Guest View Shell*.
- **`InboundWebhookVerifier` (`EM-25`):** contrato opcional para módulos e *Country Packs* registrarem verificação criptográfica de assinatura e janela anti-replay na rota reservada `/webhooks/in/{provider_or_module}/{endpoint_or_tenant_id}`, consumindo segredos de `core.tenant_secrets` (ou segredo global de infra) antes da deduplicação e do enfileiramento `202 Accepted` pelo Core.
- **`sdk.Search` (`EM-12`, `EM-75`):** cada tipo de registro diz em `Resource.Search` como a busca da barra o encontra. O Core pergunta a todos ao mesmo tempo, cada um em uma transação só de leitura, como a pessoa que busca e por no máximo 3 segundos. Substitui a interface `SearchProvider`, que nada usava. `Resource.SearchTexts` (`EM-76`) procura dentro do registro, como na descrição, e o Core procura nos comentários.
- **`sdk.WorkCalendar` (`EM-77`):** `sdk.Tx.Calendar` diz em quais dias a agência trabalha, com os feriados. Um módulo que conta dias pergunta a ele, e nunca supõe um fim de semana. O Core não tem país: os feriados de um vêm do *Country Pack* que a agência ligou (`sdk.Country.Holidays`, `EM-96`), calculados para cada ano.
- **`sdk.Cancel` (`EM-99`, versão 0.17.0):** a ação que fecha um registro que ninguém vai terminar. O Core desenha a pergunta, com o motivo e o que fazer com a repetição. `sdk.Status.Aside` marca o status que ela dá: as telas não o oferecem em uma escolha, não aceitam um cartão solto nele e não o contam no progresso. `sdk.TopicCancelled` é o evento.
- **Eventos, ações e regras prontas (`EM-78`):** `Resource.Topics` declara eventos com versão, que `Tx.Publish` grava no outbox na mesma transação. `sdk.Bulk.Version` faz de uma mudança em massa uma ação de automação. `Resource.Rules` tem regras prontas (`sdk.Rule`): o módulo encontra os registros da agência inteira, e o Core cuida da hora, de quem recebe, de não repetir e da tela.
- **`sdk.CountryPack` (`EM-84`):** um *Country Pack* descreve como os números de um país são escritos e conferidos (`sdk.Format`: máscara e pesos dos dígitos), quais identificam uma empresa e uma pessoa, e, se houver, a que serviço perguntar sobre um deles (`sdk.Lookup`). O módulo não acessa a rede: ele diz o endereço e lê a resposta, e quem faz a consulta é o Core, só quando alguém pede. `Country.IdentityCard` (`EM-102`, versão 0.18.0) dá o nome de um segundo número de uma pessoa, opcional e sem conferência, como o RG.
- **Contratos e o que se cobra (`EM-103`, versão 0.19.0):** `sdk.Deal` tem os serviços de um contrato, proposta ou orçamento, e calcula cada cobrança com a data. `sdk.FieldDeal` é o campo que o preenche, com o catálogo (`Tx.Services`) e o resumo ao lado. `sdk.PanelTable` mostra uma tabela que ninguém muda ali. `Files.Sees` esconde os arquivos de quem não pode saber deles, e `Country.Deals` diz o que é de costume nos contratos de um país.
- **Texto de um documento (`EM-104`, versão 0.20.0):** `sdk.Paper` dá a um registro uma aba com o editor, os campos prontos, as versões, quem assina e o PDF. O módulo diz entre quem é o documento e quais campos ele oferece (`PaperField`), e o Core tem os do cliente, da empresa e das assinaturas. `sdk.FieldPaper` é o mesmo editor dentro de um modelo. `Tx.Leads` e `Tx.AddLead` tratam de quem ainda não é cliente, e `Country.Deals.InWords` escreve um valor por extenso.
- **Mudanças que pedem respostas (`EM-105`, versão 0.21.0):** `sdk.Ask` é uma mudança de um registro que precisa de respostas antes, como a data em que um contrato termina. O Core mostra os campos em um painel lateral e, enquanto a pessoa escreve, o que mudaria (`sdk.Outlook`), que o módulo calcula sem gravar nada. `Record.Turns` diz quais a pessoa pode começar, `Record.Banners` o que espera uma decisão, e `PanelAsk` põe uma pergunta na própria página. `Resource.Inside` é um tipo de registro que só existe na página de outro, sem lista nem menu, e `Resource.Look` mostra o que um formulário mudaria. `Record.Locked` e `Record.Stays` dizem que ninguém mais o altera ou o exclui. `Deal.Later` tem as mudanças de uma cobrança em vigor, e `Country.Deals.Early` avisa sobre um reajuste cedo demais no país.
- **Um módulo que começa o trabalho de outro (`EM-106`, versão 0.22.0):** `Resource.Works` deixa outro módulo criar registros de um tipo, com `Tx.Works`, para entregar o que a agência vendeu. O pedido (`sdk.Order`) nunca tem um valor. `Resource.Tells` põe um painel na página do registro do outro módulo, lido também por quem não vê o tipo que o escreve. Nenhum dos dois lê as tabelas do outro, e cada um funciona sem o outro. `Resource.Overview` é uma página com as somas de um tipo de registro, e `Bulk.Look` mostra o que uma mudança em vários faria. Uma `sdk.Rule` com `On` nasce ligada, `Once` avisa uma vez, `RuleDays.Calendar` conta dias corridos, e `RuleOwners` avisa os donos da agência.
- **Assinar um documento (`EM-108`, versão 0.24.0):** `sdk.Paper.Signing` fecha o texto de um registro para as pessoas assinarem. O Core gera o PDF uma vez, guarda quem assinou e tem a aba inteira; o módulo diz quais passos podem acontecer agora (`Steps`) e o que cada um significa para o registro (`Done`), na mesma transação. `Paper.Version` diz qual versão mostrar, e desde então o Core mostra o que foi fechado, e não os campos de hoje. `Country.SignPlaces` acrescenta os lugares de um país. `Tx.MayRelease` diz se um registro assinado já pode ser excluído, e `Tx.ReleaseSigned` solta o que o Core guarda dele.
- **Índices de preços de um país (`EM-110`, versão 0.25.0):** `Country.Indices` descreve onde achar cada índice e como ler a resposta, e o Core faz o pedido quando alguém toca no botão de um `sdk.FieldIndex`. O módulo que reajusta pergunta com `Tx.Indices` e calcula com `Tx.IndexRun`, que não pergunta nada fora e diz em `Missing` o mês que ainda não saiu. `Country.Unsaid` avisa do que falta em um texto antes da assinatura, e `Country.Laws` lista os avisos nas configurações.
- **Assinar por um link (`EM-111`, versão 0.26.0):** `sdk.Signing.Send` é a permissão de quem envia um documento, e `Hears` diz quem ouve o que as pessoas fizeram. O Core tem os links, os e-mails, a página e a prova. O módulo só decide em `Steps` o que pode acontecer agora, e guarda em `Done`, com `Signed.ByLink` quando a própria pessoa fez.
- **Notas, checklists e tarefas de outro módulo (`EM-112`, versão 0.27.0):** `sdk.Notebook` e `sdk.Checklists` guardam as notas privadas e os checklists nas tabelas do próprio módulo, então projetos e contratos seguem o mesmo código. `Resource.Works` também serve para uma tarefa sozinha, sem `Templates`, e `Resource.Tells` vira uma lista, para um módulo falar na página de mais de um tipo. `Signing.Tab` sai, e `Signing.History` diz em que aba fica o que aconteceu com cada versão.
- **Valores em várias moedas (`EM-109`, versão 0.23.0):** `sdk.Money` é um valor com a sua moeda, `sdk.In` lê o de uma moeda em uma lista e `sdk.AddUp` soma sem juntar moedas. `sdk.FieldMoney` pergunta primeiro a moeda e depois o valor, com as moedas de `Field.Currencies`, e só faz a pergunta quando há mais de uma. `sdk.Service.Prices` substitui `Price` e `Currency`: um preço por moeda. `Client.Currency` diz com qual começar, e `Resource.CurrenciesUsed` conta os registros em cada moeda antes de a agência tirar uma. Um módulo que pede um valor usa `FieldMoney`, a menos que o registro já tenha uma moeda, como um contrato.
- **`TaxCalculator` (`EM-21`):** interface plugável para que módulos neutros consultem *Country Packs* (valor líquido, moeda, `country_code` origem/destino) degradando graciosamente quando nenhum *pack* está ativo.
- **`ResourceProvider` (`EM-57`):** o módulo descreve os seus registros em `sdk.Resource`, e o Core cria as rotas em `/app/<módulo>`, o item de menu, as telas, a conferência das permissões e a auditoria. O acesso ao banco vem só por `sdk.Tx`, uma transação já presa à agência, à pessoa e ao `Data Scope`.
- **Textos, checklists e documentos (`EM-58`):** `sdk.Rich` define o HTML que um texto rico pode ter e limpa o resto; `sdk.ChecklistChange` é uma mudança pequena em um checklist; e `sdk.Document` descreve um registro que o Core desenha em PDF.
- **Filtros e ações em massa (`EM-59`):** `sdk.Filter` descreve um filtro e `sdk.Bulk` uma mudança em muitos registros, feita um registro por vez, com as mesmas regras da mudança em um só. `sdk.ClientWorker` diz ao Core quanto trabalho aberto o módulo tem para cada cliente.
- **Kanban, calendário, Gantt e status da agência (`EM-60`):** `Resource.Board` devolve os cartões de uma visão, e `StatusEditor` deixa a agência escolher os status. `Target.Seen` traz o que a pessoa via, e o módulo devolve `sdk.Changed` quando outra pessoa mudou o mesmo campo. `SetStatus` recebe o status que a pessoa via.
- **Registros dentro de outros (`EM-61`):** um módulo pode ter registros divididos em partes do mesmo tipo, em um só nível, como as subtarefas. `PanelParts` as mostra na página, `Row.Parts` nas listas, e `Resource.Wholes` procura onde um registro pode entrar. `Tx.Offer` põe ao lado da mensagem um botão com a mudança que costuma vir depois, que nunca acontece sozinha.
- **Importação (`EM-62`):** um tipo de registro aceita arquivos quando declara `sdk.Import`: os campos que uma coluna pode ser, com os nomes que outras ferramentas dão a eles, e três funções, `Known` (o que já existe), `Save` (criar tudo de uma vez) e `Undo` (desfazer, menos o que alguém mudou). O Core lê o arquivo no navegador, liga as colunas, confere cada valor como o formulário faria, cria os clientes e os registros que recebem as linhas, e guarda o que veio para desfazer. O módulo nunca vê o arquivo.
- **Avisos, lembretes e repetição (`EM-63`):** o módulo diz o que aconteceu e a quem interessa com `Tx.Tell`, e o Core decide quem recebe, conforme as escolhas e as permissões de cada um. Um tipo de registro ganha avisos e lembretes com `Briefs`, que devolve o nome, o lugar e a data dos registros que a pessoa vê. O que acontece sozinho em um dia, como a próxima tarefa de uma repetição, o módulo declara como `sdk.Chore`, e o Core o executa uma vez só, em nome de quem o configurou.
- **Comentários (`EM-64`):** um tipo de registro ganha comentários com `sdk.Talk`, que diz em que aba eles ficam e quem participa: `All` é quem "Todos" chama, e `Near`, quem sabe de cada comentário. O Core guarda, mostra, conta e avisa. O tipo de registro precisa também de `Briefs`.
- **`TenantDataExporter` (`EM-32`):** contrato opcional para o pipeline assíncrono de portabilidade de tenant, permitindo que o módulo exporte e importe seus dados de `mod_<slug>` em arquivos JSONL padronizados sem expor segredos cifrados.
- **Dinheiro e Arredondamento (`EM-19`):** utilitário oficial de arredondamento determinístico e alocação de centavos residuais para *proration*, descontos e parcelas.
- **Agendamento por Fuso do Tenant (`EM-22`):** helper que varre em UTC filtrando apenas tenants cuja data/hora local atingiu a janela alvo, garantindo execução idempotente.
- **Revalidação em Notificações (`EM-17`):** workers de envio revalidam a regra de **E lógico** (`EM-04`) e a `visibility` atual antes de disparar e-mail/Slack/SMS, evitando vazar itens recolhidos para `internal_only`.
- **Ganchos de Offboarding (`EM-15`):** reação a `core.party.deactivated.v1` e `core.membership.deactivated.v1` + checagem opcional pré-desativação para alertar pendências e orientar anonimização LGPD.

### 4. Manifesto Obrigatório (`module.json`)
Todo módulo embute um `module.json` validado contra JSON Schema no CI, no build Docker e na inicialização:
- **Identidade:** `id`, `version` (SemVer), `core_sdk_version`, `kind` (`domain_module` | `country_pack`), `license`, `db_schema`.
- **Dependências (`EM-14`):** `requires` (**DAG rígido sem ciclos**, define ordem topológica das migrations) e `enhances` (integrações opcionais, **ciclos mútuos permitidos**).
- **Segurança:** `permissions.agency`, `permissions.portal`, `portal_policies` (padrão fechado), **`supports_guest_links`** e **`guest_allowed_actions`** (`EM-02`).
- **Configuração por Tenant e Segredos *Write-Only* (ADR-07):** `tenant_config_schema` (JSON Schema usado pelo Core para gerar automaticamente a tela de configurações do módulo em `core.tenant_modules.config`). Campos sensíveis marcados como **`write-only`** são roteados automaticamente pelo Core para o cofre cifrado (`core.tenant_secrets`), nunca persistidos em texto puro nem retornados em props, API ou `audit_logs`.
- **UI:** `ui_mode` (`declarative` | `hybrid`), itens de menu, abas em `ResourceDetail` e widgets usando apenas `label_key` e slots oficiais.
- **Eventos e i18n:** eventos versionados (`emits`/`subscribes`) e diretório `lang/` embutido com `en` como idioma-fonte obrigatório.

### 5. Ciclo de Vida por Tenant
1. **Instalado na Instância:** compilado no binário; migrations e catálogos sincronizados com padrão fechado.
2. **Ativo no Tenant (`enabled = true`):** dispara gancho idempotente `OnTenantEnable` para provisionamento inicial.
3. **Pausado por Segredos Ausentes (`paused_missing_secrets`, `EM-32`):** após importação portátil de um tenant em outra instância, módulos que declaram campos obrigatórios `write-only` entram automaticamente nesse estado explícito — sem quebrar o boot nem gerar falsos alertas — até que o administrador conclua o checklist guiado de reconfiguração.
4. **Desativado no Tenant (`enabled = false`):** rotas respondem `404`, menus somem, jobs/agendamentos são descartados sem retry (`EM-07`); **dados históricos permanecem intactos**.
5. **Exportação e Expurgo (*Offboarding*):** remoção definitiva somente por fluxo administrativo explícito e auditado (LGPD/GDPR).

### 6. Build Docker Extensível (`modules.yaml`) (`EM-36`)
1. Lê `modules.yaml` (ou `modules.dev.yaml` em desenvolvimento local).
2. Baixa os módulos Go, valida manifestos/compatibilidade/dependências (DAG em `requires`) e gera o arquivo de registro em `bootstrap/`. Desde o `EM-56`, `go generate ./bootstrap` faz isso antes do commit, e não o build Docker.
3. Compila apenas o frontend do Core com Node/Vite. Módulos híbridos (`ui_mode: "hybrid"`) já entregam `dist/` pré-compilado em formato ESM (`//go:embed`, servido em `/vendor/<namespace>/`), externalizando `react`, `react/jsx-runtime` e `@erp/ui-kit` via `rollupOptions.output.paths` apontando para os shims de mesma origem `/runtime/*.js` (`EM-36`, ADR-04).
4. Gera o binário Go estático único e o empacota em imagem final mínima.

### 7. Os 7 Portões de Certificação de Módulos (`laraveltest`)
1. Conformidade do `module.json`, DAG de `requires` e ausência de colisões.
2. Idempotência de boot/registro repetido.
3. Fronteira de banco (apenas `mod_<slug>`) e RLS forçado em 100% das tabelas.
4. Isolamento multi-tenant e intra-agência (`Data Scope`, `EM-11`) em rotas, serviços, broadcast e jobs.
5. Isolamento de portal (`internal_only` oculto, `404` anti-vazamento, `IsPreview(ctx)`, bloqueio de escrita em `is_preview = true` e `guest_token`).
6. Completude de i18n (chaves válidas no idioma-fonte `en` e zero strings soltas).
7. Blindagem de Design System e CSP para widgets híbridos Nível 2A (tokens semânticos, zero React duplicado, imports via `/runtime/*.js` sob `script-src 'self'`, `EM-36`).

Desde o `EM-73`, `make certify` e o CI conferem os sete, em `tests/gates`, para cada módulo do `modules.yaml` e para o de `docs/modules.md`. Enquanto o Core não carregar widgets de módulos, o portão 7 recusa `ui_mode: "hybrid"`; enquanto o Portal não tiver páginas de módulos, o portão 5 prova só que nada vaza.

Desde o `EM-74`, a fronteira do banco não depende só do portão 3: cada módulo roda com um papel próprio do PostgreSQL, que recusa a escrita no `core` e em outro módulo, e a leitura do que o Core não abre.

### 8. Boas Práticas Obrigatórias do Guia do SDK
- **Provas formais imutáveis (`EM-09`):** decisões críticas (aprovações, aceites, aditivos) devem ser persistidas em tabela própria imutável com snapshot e hash SHA-256 — nunca depender apenas de `core.audit_logs`.
- **Integridade financeira (`EM-23`):** competências e lançamentos faturados nunca são apagados ou sobrescritos (correções via estorno/crédito imutável) e eventos financeiros propagam `idempotency_key` obrigatória.
- **Concorrência (`EM-13`):** movimentações sujeitas a edição simultânea (ex.: cards de Kanban) comparam, com o registro travado, o que a pessoa via com o que está gravado, campo por campo, e respondem `412` (`EM-60`). Não há ordenação manual.