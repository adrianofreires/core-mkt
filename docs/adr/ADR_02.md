# ADR-02: Modelo de Dados do Core (`core`)

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Database (`PostgreSQL 16+`), Core Schemas, RLS, Migrations, Outbox, Attachments, Notifications
- **Related ADRs:** ADR-01, ADR-03, ADR-05, ADR-07
- **Incorporated Amendments:** `EM-01`, `EM-02`, `EM-06`, `EM-10`, `EM-11`, `EM-14`, `EM-15`, `EM-16`, `EM-17`, `EM-18`, `EM-20`, `EM-34`, `EM-35`, `EM-57`, `EM-59`, `EM-60`, `EM-61`, `EM-62`, `EM-63`, `EM-64`, `EM-65`, `EM-66`, `EM-67`, `EM-68`, `EM-69`, `EM-70`, `EM-71`, `EM-72`, `EM-74`, `EM-77`, `EM-78`, `EM-79`, `EM-81`, `EM-82`, `EM-83`, `EM-84`, `EM-85`, `EM-86`, `EM-87`, `EM-88`, `EM-89`, `EM-90`, `EM-91`, `EM-92`, `EM-94`, `EM-95`, `EM-96`, `EM-97`, `EM-98`, `EM-99`, `EM-102`, `EM-103`, `EM-104`, `EM-105`, `EM-106`, `EM-108`, `EM-109`, `EM-110`, `EM-111`

## Context

O ERP precisa de uma fundação relacional limpa, internacional (sem acoplamento fiscal/regional no núcleo), auditável e blindada para multi-tenancy, escopo intra-agência, Portal do Cliente e links convidados antes do desenvolvimento do primeiro módulo de negócio.

## Decisions

### 1. Separação de Schemas no PostgreSQL (`EM-35`)
| Schema | Dono | Conteúdo | Regra de Acesso |
| --- | --- | --- | --- |
| `framework` | `erp_migrator` (Laravel Go) | Controle de migrations, fila nativa (`jobs`, `failed_jobs`), sessões (`sessions`), usuários base e cache em banco | Isolado via `search_path=framework` nas DSNs; `public` permanece bloqueado (`REVOKE CREATE ON SCHEMA public FROM PUBLIC`); nenhum módulo consulta diretamente |
| `core` | `erp_migrator` (Casca do ERP) | Tenants, domínios, identidade, RBAC, `parties`, `entity_links`, `guest_links`, `notifications`, políticas de portal, anexos, sequências, auditoria e outbox | Módulos leem via SDK; FKs apenas para chaves estáveis autorizadas |
| `mod_<slug>` | `erp_migrator` (Módulo específico) | Tabelas de domínio do módulo | Proibido `JOIN` direto ou FK cruzada entre módulos distintos |
| `pack_<regiao>` | `erp_migrator` (Country Pack) | Regras fiscais, documentos locais e campos regulatórios | Opcional; nunca acopla o `core` a um país |

### 2. Convenções Globais de Dados
- **IDs e Códigos:** chaves primárias de negócio em **UUIDv7**. Códigos legíveis (`PRJ-2026-0042`, `APR-2026-0087`) ficam em coluna `code` separada gerada atomicamente por `core.sequences`.
- **Envelope padrão:** `tenant_id`, `created_at`, `updated_at`, `created_by`, `updated_by`, `deleted_at` (*soft delete* lógico). Entidades expostas ao portal incluem `visibility` com default `'internal_only'`.
- **Dinheiro e Moeda:** proibido `FLOAT`/`DOUBLE`. Valores monetários em `BIGINT` (menor unidade) ou `NUMERIC` exato (taxas/câmbio), sempre acompanhados de moeda **ISO 4217**.
- **Regra Multi-moeda (`EM-20`):** dashboards e métricas agrupam valores **sempre por moeda** por padrão. Conversões gerenciais aproximadas usam opcionalmente `core.exchange_rates` com indicação explícita da data de referência.
- **O que as pessoas assinam (`EM-108`):** `core.signings` tem cada versão que alguém fechou para assinar, com o PDF final, a marca dele e quem assina; `core.signing_events`, cada assinatura, recusa e anulação; `core.signed_files`, os PDFs assinados; e `core.signed_gone`, a anotação de que um registro existiu, depois que um dono o excluiu com o prazo de guarda vencido. As políticas não mostram essas tabelas a ninguém. Nada nelas muda, também para o sistema: uma correção é outra linha. O que teve uma assinatura só sai depois da anotação em `core.signed_gone`, e uma versão que ninguém assinou pode sair com o rascunho. Um gatilho de `core.attachments` protege o PDF assinado da lixeira. `core.paper_looks.keep_years` é o prazo em anos, e nulo significa sempre.
- **As moedas de uma agência (`EM-109`):** `core.tenants.default_currency` é a principal, e `other_currencies` são as outras em que ela cobra, em ordem. O sistema nunca converte um valor nem soma duas moedas. Tirar uma moeda da lista só a tira das escolhas novas: quem já tem um valor nela continua com ele. `core.services.more_prices` guarda os preços do serviço nas outras moedas, e nenhum é calculado a partir de outro. Um valor de um campo personalizado de dinheiro sem moeda está na moeda do campo, que nunca muda, e os outros têm a sua na segunda parte do valor.
- **Os meses de um índice (`EM-110`):** `core.index_months` guarda, por agência, a variação de cada mês que alguém buscou. São números públicos, mas o que cada agência buscou é dela. Um mês que ainda não saiu não tem linha, e nunca é zero.
- **Assinar por um link (`EM-111`):** `core.sign_settings` tem as escolhas da agência; `core.sign_sendings`, cada envio; `core.sign_recipients`, cada pessoa em um e-mail; `core.sign_tokens`, só a marca de cada link; `core.sign_mails`, os e-mails; `core.sign_visits`, as visitas, que duram 90 dias; `core.sign_reads`, o que quem assina pela agência já leu; `core.signed_copies`, o PDF com a folha de assinaturas; e `core.paper_sides`, se alguém escolheu quem assina. As políticas não mostram nenhuma a ninguém. O gatilho `core.check_signing_event` recusa uma segunda assinatura, uma de outro arquivo, uma sem o código pedido, uma por um link que parou e a anulação do que foi assinado aqui.
- **Datas e Fusos:** instantes exatos em **UTC** (`TIMESTAMPTZ`); datas civis sem hora em `DATE`.
- **FKs Compostas Multi-Tenant:** tabelas-pai críticas expõem chave única `(tenant_id, id)` para impedir referências cruzadas entre agências no nível do banco.
- **Paginação e Filtros (`EM-16`):** listagens e colunas sob RLS priorizam **paginação por cursor (*keyset*)** e contagens limitadas (ex.: `99+`). Filtros salvos ficam em `core.saved_filters` (`EM-59`, no lugar de `core.user_preferences`), e um filtro que a lista não tem mais é ignorado.
- **Internacionalização:** códigos/chaves de sistema em inglês; documentos e endereços neutros (`country_code` ISO 3166-1 alpha-2; documentos em `core.legal_identifiers`, sem validação nacional no Core, `EM-43`; quem confere é o *Country Pack* daquele país, quando a agência o liga, `EM-84`).

### 3. Entidades Mínimas do Schema `core` (26 tabelas base)

#### Bloco A — Multi-tenancy, Domínios e Módulos
- `core.tenants`: `slug`, `display_name`, `status` (`active`, `suspended`, `pending_deletion`), `default_locale`, `default_timezone`, `default_currency`, `branding` (JSONB), `primary_agency_domain_id`, `primary_portal_domain_id`.
- `core.tenant_domains`: `hostname` (único global lowercase/IDNA), `host_scope` (`both`, `agency_only`, `portal_only`), `kind` (`platform_subdomain`, `custom_domain`), `verification_status`, `verification_token`, `verified_at`, `tls_status`.
- `core.tenant_modules`: `module_id`, `enabled`, `installed_version`, `config` (JSONB validado pelo manifesto), `enabled_at`.

#### Bloco B — Identidade Global, RBAC, Escopo Interno e Pontes Seguras
- `core.users`: `email` (único case-insensitive), `full_name`, `avatar_attachment_id`, `email_verified_at`, `preferred_locale`, `preferred_timezone`, `status`.
- `core.roles`: `slug`, `name_key` / `custom_name`, `actor_scope` (`agency` | `portal`), `default_data_scope` (`EM-11`), `is_system`.
- `core.permissions`: catálogo global (`key`, `module_id`, `actor_scope`, `description_key`, `is_dangerous`).
- `core.role_permissions`: associação `role_id` ↔ `permission_key` com trava impedindo misturar escopos `agency` e `portal`.
- `core.user_credentials` (`EM-39`, `EM-44`): uma por agência e usuário: `tenant_id`, `user_id`, `password_hash`, `password_changed_at`. Legível apenas pelo ator `system`.
- `core.party_assignments` (`EM-41`): `party_id`, `membership_id`. Contas clientes alocadas a um membro da equipe.
- `core.memberships`: `user_id`, `tenant_id`, `actor_type` (`agency_member` | `client_user`), `party_id`, `role_id`, `data_scope` (`all`, `assigned_accounts`, `assigned_records`, `own_only` — `EM-11`), `status`.
- `core.invitations`: `email`, `actor_type`, `party_id`, `role_id`, `token_hash`, `expires_at`, `accepted_at`, `revoked_at`.
- `core.handoff_tokens`: `purpose` (`portal_preview` | `workspace_switch`), `token_hash`, `impersonator_user_id`, `target_party_id`, `target_contact_id` (vazio para alguém com todas as áreas, `EM-89`), `expires_at`, `consumed_at`.
- `core.guest_links` (`EM-02`): `party_id`, `module_id`, `resource_type`, `resource_id`, `label`, `token_hash` (apenas hash), `allowed_actions`, `require_email_otp`, `recipient_email`, `recipient_name`, `max_uses`, `use_count`, `expires_at`, `revoked_at`, `last_accessed_at`, `created_by`.

#### Bloco C — Cadastros Base Unificados e Vínculos (*Master Data*)
- `core.parties`: entidade única de organização ou pessoa (`kind`, `display_name`, `legal_name`, `country_code`, `primary_email`, `primary_phone`, `locale`, `timezone`, `default_currency`, `custom_fields` JSONB).
- `core.party_roles` (`EM-52`): `party_id`, `role_type` (`client`, `supplier`, `contractor`, `partner`, `lead`).
- `core.party_relationships`: `source_party_id`, `target_party_id`, `relation_type` (`contact_of`, `subsidiary_of`, `billing_entity_for`), `job_title` (`EM-52`), `is_primary` (`EM-82`, um contato principal por cliente).
- `core.legal_identifiers` (`EM-43`): vários documentos por cliente ou da própria agência (`party_id` nulo): `country_code`, `region_code` (estado ou município emissor), `kind` (nome definido pelo *Country Pack*), `value`, `value_normalized`, `is_primary` (um por país).
- `core.party_addresses` (`EM-82`): `label`, `street`, `number`, `extra`, `district`, `city`, `region`, `postal_code`. O país é o do cliente. Tão visível quanto ele.
- `core.client_groups` e `core.client_group_links` (`EM-82`): os grupos que a agência cria e os clientes de cada um. A equipe os lê, e só quem vê a agência inteira muda a lista.
- `core.client_notes` (`EM-82`): as notas de cada pessoa sobre um cliente. Só quem escreveu as lê.
- `core.member_profiles` e `core.member_photos` (`EM-83`): `job_title`, `phone`, `links`, `signature` e a foto de cada pessoa da equipe, naquela agência. Só o sistema os lê e grava, depois de o Core conferir quem alcança quem.
- `core.member_notes` (`EM-83`): as notas de cada pessoa sobre alguém da equipe. Só quem escreveu as lê.
- `core.catalog_items`: `code`, `kind` (`service`, `retainer`, `expense`, `product`), `name`, `unit_code`, `default_price_amount`, `currency`, `visibility`.
- `core.tags` e `core.tag_links`: classificação transversal com `color`, um hexadecimal livre (`EM-65`), e `visibility`. A tela calibra o contraste. `color_token` só existe para a versão anterior e sai em uma migration futura.
- `core.tenant_logos` (`EM-65`): o símbolo da agência, redesenhado pelo servidor. O sistema o lê, porque a tela de entrada o mostra, e só quem vê a agência inteira o grava.
- `core.party_logos` (`EM-57`): logo do cliente, um PNG pequeno que o servidor redesenha. É tão visível quanto o cliente. Também tem a foto dos contatos (`EM-82`), que só vai para quem vê o contato.
- `core.entity_links` (`EM-14`): grafo neutro entre registros de módulos distintos (`source_module`, `source_type`, `source_id`, `target_module`, `target_type`, `target_id`, `relation_type`, `visibility`), eliminando necessidade de `JOIN` cruzado entre schemas. Exige validação via autorizador antes de expor destinos no portal.
- `core.exchange_rates` (`EM-20`, opcional): `base_currency`, `quote_currency`, `rate` (`NUMERIC`), `effective_date` (`DATE`), `source`.

#### Bloco D — Transparência do Portal
- `core.portal_policy_definitions`: catálogo global (`policy_key`, `module_id`, `default_enabled`, `description_key`), incluindo `core.guest_links.enabled` (`EM-02`).
- `core.portal_policy_values`: `policy_key`, `party_id` (nulo = padrão da agência; preenchido = exceção da conta), `enabled`, `config` JSONB.
- `core.portal_accesses` (`EM-89`): o acesso de cada contato (`party_id`, `contact_id`, `areas`, `email`, `invitation_id`, `membership_id`). As políticas não o mostram a ninguém: o Core primeiro pergunta, como a pessoa, se ela vê o cliente.
- `core.client_messages` (`EM-90`): o que a agência e um cliente escrevem um ao outro em um registro (`party_id`, `record_key`, `record_id`, `author_id`, `from_client`, `body`, `erased_at`). Fica fora de `core.comments` de propósito. Só o ator `system` a lê, depois que o módulo confere quem vê o registro.

#### Bloco E — Serviços Transversais
- `core.attachments` (`EM-01`, `EM-06`): `disk`, `object_key`, `original_name`, `mime_type`, `size_bytes`, `checksum_sha256`, **`party_id`** (opcional/nulo para arquivos internos sem cliente), `visibility`, `owner_module`, `owner_entity_type`, `owner_entity_id`, `scan_status` (`pending` | `clean` | `quarantined` — apenas `clean` é servível ao portal), **`parent_attachment_id`** e **`variant_kind`** (`original` | `thumbnail` | `poster` | `web_preview` — variantes herdam `visibility` do pai). Upload de arquivos grandes usa **upload direto multipart pré-assinado** para S3. **O que existe desde o `EM-86`:** `record_key` e `record_id` no lugar do dono, `state` (`sending` | `checking` | `ready` | `refused`) no lugar de `scan_status`, a miniatura na própria linha, e um só PUT pré-assinado, com o tamanho exato na assinatura, em vez de multipart. `visibility` vem de `shown_to`, o cliente a quem o arquivo foi mostrado, e `from_client` diz que foi ele quem o enviou (`EM-90`). As variantes ainda não existem.
- `core.sequences` (`EM-18`): `scope_key` (suporta escopo composto, ex.: `projects.task:<project_id>`), `period_key`, `prefix_template`, `next_value`, `padding`. Códigos emitidos são **imutáveis**; atualizar ao final da transação reduz *lock contention*.
- `core.notifications` (`EM-17`, `EM-63`): avisos de cada pessoa (`membership_id`, `kind`, `record_key`, `record_id`, `details`, `read_at`), sem o nome do registro, + `core.notification_preferences`, `core.notification_mutes` e `core.reminders`. Só a própria pessoa lê o que é dela; um lembrete, quem o escreveu e quem o recebe.
- `core.comments` (`EM-64`): comentários da equipe em qualquer registro (`record_key`, `record_id`, `root_id`, `author_id`, `body`, `edited_at`, `deleted_at`), + `core.comment_marks`, com quem marcou "Ciente". Só o ator `system` os lê, depois que o módulo confirma que a pessoa vê o registro.
- `core.time_entries`, `core.timers`, `core.hour_values` e `core.work_terms` (`EM-66`): o tempo lançado em qualquer registro (`record_key`, `record_id`, `day`, `minutes`, `rate`, `currency`), o cronômetro de cada pessoa, o valor da hora de uma tarefa ou de um projeto, e a jornada e o valor de cada pessoa. As políticas não os mostram a ninguém: o Core confere antes quem vê o registro.
- **Cronômetro sem registro (`EM-97`):** `core.timers.record_key` e `record_id` podem ficar vazios, sempre os dois, até a pessoa dizer em que trabalha. `core.time_entries` continua exigindo o registro, então nenhum tempo vira hora sem ele.
- **Navegadores (`EM-98`):** `core.push_devices` tem cada navegador ligado, `core.push_choices`, o que cada pessoa escolheu, e `core.push_waiting`, só o identificador do que espera para sair. As policies não mostram nenhuma a ninguém, só ao Core. O gatilho `push_ends_with_session` apaga o navegador na mesma transação que termina a sessão dele, para que nenhum código possa esquecer.
- **Tarefa cancelada (`EM-99`):** `mod_projects.tasks.status` aceita `cancelled`, que fecha a tarefa (`done_at` preenchido) sem contar como entrega. Não é um status da agência: `task_statuses` recusa esse nome. O motivo e o prazo original não têm coluna: vêm do histórico, em `mod_projects.activity`.
- `core.party_changes` (`EM-67`): o que um cliente ou contato tinha antes de cada mudança (`party_id`, `client_id`, `changes` com o valor antigo e o novo). Só mostra a quem vê o cliente, e some junto com ele. A coluna `core.permissions.always_on` marca as partes fixas do sistema.
- `core.review_versions`, `core.review_items` e `core.review_decisions` (`EM-88`): as versões do que a equipe aprova (`record_key`, `record_id`, `number`, `caption`, `sent_at`), os arquivos ou links de vídeo de cada uma, em ordem, e as decisões, com a marca SHA-256 do que foi decidido. Só um rascunho muda; o que foi enviado e o que foi decidido, nunca. `core.comments` ganha o número, a versão e o lugar (`place`) de um comentário, e quem o resolveu. Só o ator `system` as lê, depois que o módulo confere quem vê o registro.
- `core.review_approvers`, `core.review_sendings`, `core.review_recipients`, `core.review_answers` e `core.review_notes` (`EM-91`): quem pode aprovar por um cliente, cada versão que foi enviada a ele, a quem, o que responderam e a conversa com ele, fora de `core.comments` de propósito. De um envio só muda a retirada, uma vez, e nunca depois de uma resposta; destinatários e respostas nunca mudam. `core.guest_links` ganha `contact_id` e a conta dos códigos enviados. Só o ator `system` as lê, depois que o módulo confere quem vê o registro.
- `core.contact_notices`, `core.contact_mails` e `core.contact_mail_links` (`EM-92`): os avisos de cada contato, só com identificadores e com a situação do e-mail; o que cada pessoa quer receber (`refused` é o que ela mesma desligou); e o hash do link que abre essas escolhas. Só o ator `system` as lê.
- `core.client_access_asks` (`EM-94`): o que a equipe pediu ao cliente sobre um acesso (`what`, `contacts`, `note`, `canceled_at`), um pedido por vez, que some quando o cliente o atende. `core.client_accesses` ganha a situação (`state`: esperando, guardado ou apagado) e `in_portal`. Só o ator `system` as lê, depois que o Core confere quem vê o cliente.
- `core.announcements` e `core.announcement_people` (`EM-95`): cada anúncio, com o público e o prazo, e o que cada pessoa fez com ele (leu, foi lembrada, e a situação do e-mail). Ninguém recebe uma cópia: o público é calculado na leitura. Só o ator `system` as lê, depois que o Core confere quem é a pessoa.
- `core.client_brands` (`EM-87`): a identidade da marca de cada cliente, uma linha por parte (`section`: logos, regras do logo, cores, fontes, imagens, voz e o resto), com o conteúdo de agora, o de antes da última mudança (`before`, para desfazer) e um número (`revision`) que impede uma pessoa de gravar por cima da outra. Os arquivos ficam em `core.attachments` e os campos personalizados em `core.custom_values`, com a chave `core.brand` e o ID do cliente. Só o ator `system` a lê, depois que o Core confirma que a pessoa vê o cliente, ou um registro dele.
- `core.companies` e `core.company_signers` (`EM-102`): as empresas com que a agência assina contratos, com uma padrão por agência, e quem responde por cada uma. Têm dados pessoais, então as políticas não as mostram a ninguém: só o Core lê, depois de conferir que a pessoa cuida da agência. Uma empresa nunca é excluída, só arquivada.
- `core.services` (`EM-103`): o catálogo de serviços da agência, com o preço de costume e o que está incluído. As políticas não o mostram a ninguém: o Core o lê para quem cuida do catálogo ou pode ver os valores de um contrato. Um contrato guarda uma cópia da linha e só o ID de onde ela veio, então um serviço sai do catálogo sem mudar contrato nenhum. As tabelas do contrato são de `mod_contracts`.
- `core.papers`, `core.paper_versions`, `core.paper_signers` e `core.paper_looks` (`EM-104`): o texto de um registro, como um contrato, cada versão dele com quem a salvou, quem assina por cada lado, e a aparência do papel de cada agência. O texto guarda só os nomes dos campos, e nunca os valores. Têm dados pessoais e os valores do contrato, então as políticas não as mostram a ninguém: só o ator `system` as lê, depois que o módulo confere quem vê o registro. Quem recebe um contrato sem ser cliente é uma linha de `core.parties` sem o papel de cliente, e fica fora da lista de clientes. Os modelos são de `mod_contracts`.
- `mod_contracts.terms` e `mod_contracts.signatures` (`EM-105`): o que mudou em um contrato assinado (reajuste, renovação ou aditivo), cada linha com tudo o que vale a partir do primeiro dia dela, e quem assinou, quando e onde. A linha do contrato guarda o que foi assinado e nunca é reescrita por uma mudança, então o valor de um dia passado sai do que valia nele, e não de uma conta feita com o valor de hoje. As duas seguem o alcance do contrato.
- `mod_contracts.works` e `mod_contracts.skips` (`EM-106`): qual projeto entrega cada linha de um contrato, e os reajustes que a agência deixou passar, com quem decidiu e o motivo. O projeto é de outro módulo, então a coluna guarda só o ID, sem chave estrangeira, e o Contratos pergunta por ele ao SDK. `mod_projects.tasks.service_id` diz de qual linha veio cada tarefa. As duas tabelas seguem o alcance do contrato.
- `core.holidays` (`EM-77`): os dias sem trabalho da agência (`name`, `from`/`to`, `yearly`, e `source`, que diz se alguém o digitou ou se veio de um módulo). Os de um *Country Pack* não entram na tabela: são calculados, e `core.tenant_modules` guarda o que a agência escolheu (`EM-96`). Os dias da semana com trabalho e o limite de horas de um dia ficam em `core.tenants` (`work_days`, `long_day_hours`).
- `core.automations`, `core.automation_runs` e `core.automation_marks` (`EM-78`): o que a agência escolheu em cada regra pronta (`enabled`, `settings`, `done_on`), o histórico de 90 dias (`told`, `already`, `failed`, `next_at`) e o que cada pessoa já ouviu sobre cada registro. Só quem vê a agência inteira lê as duas primeiras, e só o sistema lê a última.
- `core.mail_templates` (`EM-79`): o assunto e o texto que a agência escreveu para um e-mail, por idioma. Só quem vê a agência inteira muda, e o sistema só lê. `core.tenants.mails_off` tem os e-mails desligados, sem os que deixam alguém entrar.
- `core.custom_fields`, `core.custom_values` e `core.custom_changes` (`EM-81`): os campos que a agência criou em cada tipo de cadastro (`record_key`, `kind`, `options`, `position`, `width`, `required`, `restricted`, `disabled_at`), o valor de cada registro e o histórico das mudanças. O sistema os lê depois que o módulo confirma que a pessoa vê o registro, e um campo restrito só aparece para quem tem `core.fields.restricted`.
- `core.user_preferences`: preferências de UI por usuário/tenant (JSONB).

#### Bloco F — Auditoria e Eventos Confiáveis
- `core.audit_logs`: *append-only* (`occurred_at`, `actor_type`, `actor_user_id`, `guest_link_id`, `impersonator_user_id`, `is_preview`, `action`, `module_id`, `entity_type`, `entity_id`, `request_id`, `ip_address`, `diff_redacted` JSONB). Projetada para particionamento mensal.
- `core.outbox_events`: `event_name` versionado (ex.: `contracts.retainer.activated.v1`, `core.party.deactivated.v1` [`EM-15`], `core.membership.deactivated.v1` [`EM-15`]), `module_id`, `aggregate_type`, `aggregate_id`, `payload` JSONB, `status`, `available_at`, `attempts`, `last_error`.

### 4. Roles de Banco e Row-Level Security (RLS) (`EM-34`, `EM-35`)
- **`erp_migrator`:** proprietário dos schemas (`framework`, `core`, `mod_*`, `pack_*`); executa exclusivamente migrations e sincronização de catálogos, sem `SUPERUSER`.
- **`erp_app`:** usado pela aplicação HTTP e workers; sem `SUPERUSER`, sem `BYPASSRLS` e sem permissão de DDL. Recebe privilégios DML (`SELECT`, `INSERT`, `UPDATE`, `DELETE`) e `USAGE`/`SELECT` em sequences automaticamente via `ALTER DEFAULT PRIVILEGES FOR ROLE erp_migrator` em cada schema (`EM-35`).
- **`erp_module` e `erp_mod_<slug>` (`EM-74`):** papéis sem login. Cada comando de um módulo roda com o papel dele (`SET LOCAL ROLE`), que só escreve no próprio schema e só lê do `core` o que uma migration do Core abre para `erp_module`. O que é do Core na mesma transação roda como `erp_app`. A `erp_migrator` cria esses papéis, e por isso tem `CREATEROLE`.
- **`erp_control` (`EM-40`):** login exclusivo do super admin para criar, suspender e excluir agências. Sem acesso a clientes, sessões, credenciais, segredos ou dados de módulos. Nunca configurado nos containers `app` e `worker`.
- **Isolamento de `search_path` (`EM-35`):** tanto `DATABASE_MIGRATION_URL` (`erp_migrator`) quanto `DATABASE_URL` (`erp_app`) fixam `search_path=framework`, isolando tabelas nativas do Laravel Go fora de `public`.
- **Injeção segura de contexto por transação (`EM-34`):** o Core **não** executa `SET LOCAL app.current_tenant_id = $1` diretamente (pois o protocolo *extended query* do `pgx` rejeita parâmetros posicionais em `SET`). Toda transação tenant-scoped aplica o contexto via:
  ```sql
  SELECT set_config('app.current_tenant_id', $1, true);
  ```
  O terceiro argumento (`is_local = true`) mantém estritamente o escopo da transação corrente (*fail-closed* após `COMMIT`/`ROLLBACK` e seguro para connection pooling), aplicando: `app.current_tenant_id`, `app.actor_type`, `app.current_membership_id`, `app.current_party_id`, `app.is_preview`, `app.current_resource_id`, `app.guest_module_id`, `app.data_scope` e `app.current_user_id` (`EM-41`).
- Camadas de política:
  1. Isolamento permissivo por `app.current_tenant_id`.
  2. Escopo intra-agência (`EM-11`) quando `actor_type = 'agency_member'` e o módulo aplica restrição por conta/projeto.
  3. Restrição de leitura para `client_user` (exige `party_id` igual ao cliente ativo e `visibility = 'client_visible'`, respeitando hierarquia ancestral `EM-10`).
  4. Restrição adicional para `guest_token` (`EM-02`): exige `resource_id = app.current_resource_id` e `visibility = 'client_visible'`.
  5. Bloqueio restritivo de escrita (`INSERT`/`UPDATE`/`DELETE`) quando `app.is_preview = true`.

### 5. Fila Nativa vs. Transactional Outbox
- **Fila nativa (`jobs`):** tarefas diretas e pontuais na mesma transação (e-mails, thumbnails, PDFs).
- **Outbox (`core.outbox_events`):** fatos de domínio entre módulos e integrações externas. Um relay no `worker` consome eventos com `SKIP LOCKED` e faz *fan-out* para listeners inscritos (entrega *at-least-once*, exigindo consumidores idempotentes). O primeiro consumidor são os avisos (`EM-63`), escritos na mesma transação que marca o evento, então cada um chega uma vez só.

### 6. Ordem de Migrations e Atualizações Seguras (`EM-35`)
- **Execução em fases:** `framework` → `core` → módulos em **ordem topológica** (respeitando `requires` no `module.json` — grafo sem ciclos / DAG). Timestamps ordenam apenas migrations internas do mesmo módulo.
- **Advisory lock com sessão fixada (`EM-35`):** como `pg_advisory_lock` é vinculado à sessão TCP no PostgreSQL, o runner de migrations **deve** adquirir uma conexão dedicada com `conn, err := db.Conn(ctx)` antes de chamar `pg_advisory_lock`, executando `pg_advisory_unlock` na mesma conexão via `defer` antes de `conn.Close()`.
- **Schema vs. Data migration:** alterações estruturais rápidas rodam no job `migrate`; *backfills* pesados em tabelas grandes rodam como jobs idempotentes no `worker`.
- **Expand & Contract:** mudanças destrutivas acontecem em duas releases consecutivas. O `app` valida a versão mínima compatível de schema antes de aceitar tráfego.