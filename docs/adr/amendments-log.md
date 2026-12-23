# Registro de Emendas dos ADRs (`amendments-log`)

Este documento rastreia todas as emendas arquiteturais identificadas durante os testes de mesa dos módulos pilotos e o Spike Técnico, com IDs imutáveis para garantir que nenhuma decisão se perca na evolução dos ADRs.

## Rodada 1 — Piloto 1: `creative_approvals` (Aprovação de Criativos)

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-01** | P0 | Adicionar `party_id` (nulo p/ internos) em `core.attachments`, definir bloqueio para `scan_status` ≠ `clean`, TTL curto em URLs pré-assinadas (`private, no-store`) e contrato `AttachmentAuthorizer` no SDK | ADR-02, ADR-03 | **Aprovado** |
| **EM-02** | P0 | Links Convidados sem senha (`guest_token`, `core.guest_links`, `/g/*`, OTP opcional, anti-bot contra *unfurling*, `GuestResourceResolver`, `Guest View Shell` e trava `core.guest_links.enabled`) | ADR-01, ADR-02, ADR-03, ADR-04, ADR-05 | **Aprovado** |
| **EM-03** | P0 | Confirmação explícita de troca de marca para contatos multi-marca ao abrir links diretos (sem troca silenciosa e sem `404` seco) | ADR-01, ADR-04 | **Aprovado** |
| **EM-04** | P0 | Regra booleana explícita de **E lógico**: *módulo ativo* **E** *política de portal* **E** *permissão do papel* **E** *visibilidade `client_visible`* | ADR-01 | **Aprovado** |
| **EM-05** | P0 | Separação obrigatória de canais Broadcast / `Live Props` (`agency` vs. `portal` vs. `guest`) para evitar vazamento lateral de atividade interna | ADR-04, ADR-05 | **Aprovado** |
| **EM-06** | P1 | Upload direto multipart para S3/MinIO, variantes derivadas (*thumbnail*, *poster*, versão web) herdando `visibility`, e processamento de mídia fora da imagem *distroless* | ADR-02, ADR-05 | **Aprovado** |
| **EM-07** | P1 | Helper `IsPreview(ctx)` no SDK + checagem no Portão 5 do CI; descarte limpo (sem retry) em jobs de módulo desativado | ADR-03 | **Aprovado** |
| **EM-08** | P1 | Exceção de **Superfície Física (`dir="ltr"` isolado)** para mídia/coordenadas/timers em RTL; modo lote/coleção no `ApprovalWorkspace` | ADR-04 | **Aprovado** |
| **EM-09** | P2 | Guia SDK: padrão de tabela própria imutável com snapshot/SHA-256 para decisões formais (não depender apenas de `core.audit_logs`) | ADR-03 / Guia SDK | **Aprovado** |

## Rodada 1 — Piloto 2: `projects` (Projetos / Tarefas)

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-10** | P0 | Consistência hierárquica de visibilidade (filho `client_visible` sob pai `internal_only` não vaza) e agregações/contadores do portal calculados exclusivamente sob escopo visível | ADR-01, ADR-02, ADR-05 | **Aprovado** |
| **EM-11** | P0 | Escopo de acesso intra-agência (`Data Scope`: `all` vs. `assigned_accounts` vs. `assigned_records`), adicionando `app.current_membership_id` ao contexto transacional RLS para cobrir freelancers e projetos privados | ADR-01, ADR-02, ADR-03, ADR-05 | **Aprovado** |
| **EM-12** | P1 | Interface `SearchProvider` para busca global na *Command Palette* (timeout curto + RLS) e menções `@usuario` como tokens estruturados (mascarando nomes sob `show_assignees = false`) | ADR-03, ADR-04 | **Aprovado** |
| **EM-13** | P1 | Contrato de mutação no `KanbanBoard`/`CalendarTimeline` (`allowed_transitions`, `can_reorder`, modo preview sem otimismo enganoso), *optimistic locking* (`version`/`ETag`) e ordenação fracionária | ADR-03, ADR-04 | **Aprovado** |
| **EM-14** | P0 | Separar formalmente `requires` (DAG sem ciclos) de `enhances` (ciclo opcional permitido); criar `core.entity_links` (com autorizador contra vazamento) e generalizar slots de abas/seções em `ResourceDetail` | ADR-02, ADR-03, ADR-04 | **Aprovado** |
| **EM-15** | P1 | Eventos de ciclo de vida do Core (`core.party.deactivated.v1`, `core.membership.deactivated.v1`) e gancho opcional pré-desativação para pendências e anonimização LGPD | ADR-02, ADR-03 | **Aprovado** |
| **EM-16** | P1 | Paginação por cursor (*keyset*) e contagem limitada (`99+`) em `ResourceList`/colunas do `KanbanBoard`; validação e descarte gracioso de filtros salvos em `core.user_preferences` | ADR-02, ADR-04 | **Aprovado** |
| **EM-17** | P1 | Tabela unificada `core.notifications` + preferências de canal por usuário/agência, com revalidação da regra de **E lógico** (`EM-04`) no momento do envio no `worker` | ADR-02, ADR-03, ADR-04 | **Aprovado** |
| **EM-18** | P2 | Guia de `scope_key` composto/imutabilidade/contenção em `core.sequences`; `CalendarTimeline` respeitando primeiro dia da semana do `locale` e navegação/drag RTL no `KanbanBoard` | ADR-02, ADR-04 | **Aprovado** |

## Rodada 1 — Piloto 3: `retainers` (Contratos / Recorrência)

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-19** | P1 | Utilitário oficial de **arredondamento determinístico** e alocação de centavos residuais no SDK (para *proration*, descontos e parcelas) | ADR-03 | **Aprovado** |
| **EM-20** | P1 | Regra multi-moeda em dashboards/métricas: **agrupar sempre por moeda** por padrão; opcionalmente prever `core.exchange_rates` para conversão gerencial informativa | ADR-02, ADR-04 | **Aprovado** |
| **EM-21** | P1 | Contrato opcional **`TaxCalculator`** no SDK para que módulos neutros consultem *Country Packs* sem acoplar regras fiscais no Core | ADR-03 | **Aprovado** |
| **EM-22** | P1 | Helper no SDK para **agendamento ciente de fuso horário do tenant** (varredura em UTC filtrando tenants cuja hora/data local atingiu a janela alvo) | ADR-03, ADR-05 | **Aprovado** |
| **EM-23** | P2 | Guia SDK: padrão de **estorno/crédito imutável** (nunca apagar competência faturada) e propagação obrigatória de `idempotency_key` em eventos financeiros | ADR-03 / Guia SDK | **Aprovado** |

## Rodada 2 — Delta dos 3 Pilotos × ADR-06 e ADR-07

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-24** | P0 | Vincular `Data Scope` (contas/escopo permitido) a `core.webhook_endpoints` e aplicar o filtro antes do *fan-out* no relay do Outbox | ADR-02, ADR-06, ADR-05 | **Aprovado** |
| **EM-25** | P0 | Definir contrato oficial de **Webhooks de Entrada (*Inbound Webhooks*)**: rota `/webhooks/in/*`, verificação de assinatura via `core.tenant_secrets`/infra, anti-replay, deduplicação por `external_event_id` e enfileiramento `202` | ADR-02, ADR-03, ADR-06, ADR-07 | **Aprovado** |
| **EM-26** | P0 | Estender `AttachmentAuthorizer` para `actor_type = 'api_client'` e validar `core.tenant_quotas` + tamanho máximo assinado na policy S3/MinIO *antes* de emitir URL de upload multipart | ADR-02, ADR-03, ADR-06, ADR-07 | **Aprovado** |
| **EM-27** | P0 | Especificar `core.api_idempotency_keys` com hash do payload (`409` em corrida concorrente com `Retry-After`, `422` em reuso com payload diferente e replay da resposta salva) | ADR-02, ADR-06, ADR-05 | **Aprovado** |
| **EM-28** | P1 | Política configurável de fallback para `critical-auth` quando *BYO-SMTP* falha + exibição de status `bounced`/`suppressed` na UI de convites, links convidados e contatos (com liberação auditada) | ADR-01, ADR-07 | **Aprovado** |
| **EM-29** | P1 | Política de pré-visualização segura para PDFs (sem JS embutido) e banners HTML5 (somente em `iframe sandbox` hospedado na origem isolada de storage, sem `allow-same-origin`) | ADR-04, ADR-07 | **Aprovado** |
| **EM-30** | P1 | Janela máxima de revalidação/inatividade em sessões SSO/OIDC (prevendo *Back-Channel Logout* futuro) e revogação imediata de `core.user_sessions` + tokens OAuth ao disparar `core.membership.deactivated.v1` | ADR-01, ADR-07 | **Aprovado** |
| **EM-31** | P1 | Controle de concorrência/taxa por `(tenant_id, webhook_endpoint_id)` na fila `webhooks`, tratamento de `429` + `Retry-After` sem acionar *circuit breaker* e previsão de eventos de resumo em lote | ADR-06, ADR-07 | **Aprovado** |
| **EM-32** | P1 | Estado explícito `paused_missing_secrets` após importação portátil de tenant para módulos, *BYO-SMTP* e webhooks dependentes de credenciais, com checklist guiado de reconfiguração | ADR-03, ADR-07 | **Aprovado** |
| **EM-33** | P1 | Governança de slots de portal para widgets Nível 2B (fechado por padrão sob `EM-04`), renovação curta de token via `postMessage` e restrição somente leitura (`GET`) para chamadas API originadas de `is_preview = true` | ADR-04, ADR-06 | **Aprovado** |

## Rodada 3 — Spike Técnico (`v1.1` → `v1.2`)

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-34** | P0 | Substituir `SET LOCAL app.current_tenant_id = $1` por `SELECT set_config('app.current_tenant_id', $1, true)` em todas as transações RLS (compatível com *prepared statements* do `pgx` mantendo escopo estrito de transação e *fail-closed* `0` linhas em reuso de conexão no pool) | ADR-01, ADR-02, ADR-06, ADR-07 | **Aprovado** |
| **EM-35** | P0 | Fixar `search_path=framework` nas DSNs (`erp_migrator` e `erp_app`) mantendo `public` bloqueado e `ALTER DEFAULT PRIVILEGES` sem `GRANT` manual; exigir sessão TCP fixada via `db.Conn(ctx)` para `pg_advisory_lock` no runner topológico de migrations rodando sempre em conexão direta (fora de PgBouncer *transaction pooling*) | ADR-02, ADR-05, ADR-07 | **Aprovado** |
| **EM-36** | P0 | Substituir `<script type="importmap">` inline em widgets Nível 2A pela ponte `window.__ERP_HOST__` + endpoints ESM de mesma origem (`/runtime/react.js`, `/runtime/jsx-runtime.js`, `/runtime/ui-kit.js`) via `rollupOptions.output.paths` no build do módulo, mais `build.rollupOptions.external: [/^\/vendor\//]` no `vite.config.ts` do Shell (mantendo CSP `script-src 'self'`) | ADR-03, ADR-04 | **Aprovado** |
| **EM-37** | P1 | Travar baseline oficial do framework em `require go.laravel.com v0.4.0` em `go.mod`/`go.sum` e tornar os 4 testes do Spike (`TestRLSConcurrentIsolation`, `TestTopologicalMigrationsAndAdvisoryLock`, `TestRuntimeLeastPrivilege`, `TestWidgetLevel2ABuildAndCSP`) gate obrigatório de regressão no CI | ADR-05 | **Aprovado** |

### Critérios de Verificação do Spike Técnico (`EM-34` a `EM-37`)

| Emenda | Experimento | Critério de Verificação Automatizado |
| :--- | :--- | :--- |
| **EM-34** | Exp. 2 | 50 goroutines concorrentes sob `-race` disputando `MaxOpenConns=4`: 0 vazamentos entre tenants, 100% dos `INSERT` cruzados barrados por `WITH CHECK` e consulta fora de transação retornando `0` linhas |
| **EM-35** | Exp. 1 e 3 | `laravel migrate` cria tabelas exclusivamente em `framework` (`0` em `public`); `laravel dev` + `queue:work` operam com `erp_app` sem `permission denied`; 2 runners concorrentes serializam (`N` vs. `0` aplicadas) com ordem topológica vencendo timestamp invertido |
| **EM-36** | Exp. 4 | Bundle ESM do widget sem React embutido (~1–3 KB), hooks (`useState`/`useEffect`) ativos sem `Invalid hook call`, CSS custom properties reativas, *Error Boundary* isolando falhas e CSP estrito `script-src 'self'` |
| **EM-37** | Exp. 1–4 | Workflow de CI falha o merge se qualquer dos 4 testes de regressão arquitetural quebrar ou se `erp_app` passar a exigir DDL após upgrade de framework/dependências |

## Rodada 4 — Fundação segura (Milestone 1)

Auditoria de isolamento em PostgreSQL 16 real, conectada como `erp_app`. As políticas de `M1.1` a `M1.4` separavam as agências entre si, mas confiavam em qualquer ator dentro da mesma agência. Código em `internal/core/schema/migrations/0007_actor_isolation_hardening.sql`.

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-38** | P0 | Isolamento por **ator × operação** em toda tabela do `core`, com políticas `TO erp_app` e recusa por padrão. Cliente e convidado não leem equipe, papéis, módulos, sessões nem eventos, e não alteram a agência. Serviços internos usam o ator **`system`** via `rls.WithSystemTx`, ausente do `sdk/` e recusado por `rls.WithTenantTx` | ADR-01, ADR-02 | **Aprovado** |
| **EM-39** | P0 | RLS forçado em `core.users` (fronteira = vínculo com a agência atual) e hash de senha movido para **`core.user_credentials`**, acessível só ao ator `system` | ADR-02, ADR-07 | **Aprovado** |
| **EM-40** | P0 | Plano de controle do super admin em login próprio, **`erp_control`** (`DATABASE_CONTROL_URL`), sem acesso a dados de negócio. Substitui a variável `app.control_plane`, que a própria aplicação podia ligar | ADR-02, ADR-05 | **Aprovado** |
| **EM-41** | P0 | `Data Scope` aplicado pelo banco (`app.data_scope`, `app.current_user_id`) em clientes, contatos, links convidados e políticas, com a tabela **`core.party_assignments`**. Escopo ausente não enxerga nenhum cliente | ADR-01, ADR-02 | **Aprovado** |
| **EM-42** | P1 | Matriz executável de isolamento no CI: tabela nova em `core` sem regra declarada **quebra o build** | ADR-05 | **Aprovado** |
| **EM-43** | P1 | **País e razão social na agência** e vários documentos por agência e por cliente em `core.legal_identifiers`, por país, região emissora e tipo. O Core guarda e o *Country Pack* valida. Substitui `tax_id` e `tax_id_type` em `core.parties` | ADR-02 | **Proposto** |
| **EM-44** | P0 | **Uma senha por agência** para a mesma pessoa (`core.user_credentials` com chave `tenant_id` + `user_id`). A identidade segue única. Substitui a credencial global do ADR-01 | ADR-01, ADR-02 | **Aprovado** |

### Limites conhecidos (`EM-38` a `EM-44`)
- O RLS protege contra **erro de código** (consulta sem filtro, tela que esquece uma checagem). Ele não protege contra quem consegue executar SQL arbitrário como `erp_app`, porque esse invasor também pode definir `app.current_tenant_id` e `app.actor_type`. Contra isso valem consultas parametrizadas e a revisão de todo uso de `rls.WithSystemTx`.
- `assigned_records` em `core.parties` equivale a contas atribuídas mais as criadas pelo próprio usuário. A atribuição por projeto ou tarefa pertence à tabela de cada módulo.
- `core.user_credentials` e `core.legal_identifiers` removem colunas sem as duas releases do *Expand & Contract*, o que só é aceitável porque ainda não existe versão publicada.
- `core.users.mfa_enabled` continua global, embora a senha agora seja por agência. O login e o 2FA ainda não existem; o 2FA por agência deve ser decidido junto com a tela de login.

## Rodada 5 — Aplicação ligada (Milestone 2)

| ID | Prioridade | Resumo da mudança | ADRs afetados | Status |
| :--- | :--- | :--- | :--- | :--- |
| **EM-45** | P1 | **Um só comando de migrations**, `erp:migrate`: aplica as do framework e depois as do Core, com `DATABASE_MIGRATION_URL`. Recusa qualquer login que não seja o dono dos schemas, inclusive superusuário, porque as permissões automáticas da `erp_app` só valem para tabelas criadas pelo dono. A tabela `framework.users` do projeto inicial sai, e a identidade fica só em `core.users`. A fronteira entre `sdk/`, `modules/`, `internal/core/` e o framework passa a ser conferida pelas dependências reais (`go list -deps`) | ADR-02, ADR-05, ADR-08 | **Proposto** (o merge do PR aprova) |
| **EM-46** | P1 | **Aplicação ligada por domínio.** Toda requisição, inclusive arquivos estáticos, passa pela resolução do domínio, e domínio desconhecido recebe 404. As sondas passam a ser `/up` e `/ready` também no código, e o aplicativo responde 503 enquanto o banco não tiver todas as migrations do binário (banco mais novo é aceito, para permitir voltar uma versão). O `/ready` não consulta Redis enquanto o Core não o usar. A CSP é estrita com nonce por resposta, sem `unsafe-inline`. O log de requisições registra o padrão da rota, nunca o caminho, que pode conter token. As linhas de erro 5xx do framework ainda gravam o caminho, o que precisa ser resolvido antes do primeiro link com token (redefinição de senha e convites). O comando `agency:create` usa a `erp_control` e a `erp_app` em transações separadas: a agência nasce suspensa e só fica ativa quando está completa. O operador responde pelo domínio, que nasce verificado. A imagem Docker leva `public/` ao lado do binário, em vez de embutido, porque o framework lê os arquivos do disco | ADR-01, ADR-05, ADR-07 | **Proposto** (o merge do PR aprova) |
| **EM-47** | P1 | **Textos em catálogos, com ICU no servidor e no navegador.** Resolve a pendência do ADR-08: o formato próprio do framework fica só para as mensagens dele (`lang/pt_BR.json`), e todo texto do ERP usa ICU em `lang/core/<idioma>.json`. O servidor aceita um subconjunto do ICU (variável, plural e select) e recusa o resto, para que ele e o navegador (`intl-messageformat`) deem o mesmo resultado, conferido pelos mesmos casos de teste. O idioma segue a ordem agência, navegador e inglês; a escolha da pessoa entra na frente com o login. O navegador baixa um catálogo por idioma em `/i18n/<versão>/<idioma>.json`, guardado para sempre enquanto os textos não mudam. O `Share` não envia `i18n_version`: o endereço do catálogo e a direção do texto vão no `<html>`, e trocar de idioma ou publicar textos novos recarrega a página. O CI reprova chave sem tradução em qualquer idioma e texto fixo na tela (`npm run i18n:check`). Catálogos de módulos ficam para o primeiro módulo | ADR-04, ADR-08 | **Proposto** (o merge do PR aprova) |
| **EM-48** | P0 | **Login da equipe pelo Core.** O login fica em `/auth/agency/login`, só para vínculos `agency_member`, com a senha daquela agência. Toda recusa tem a mesma mensagem e o mesmo trabalho, para não revelar quem tem conta. O cookie leva um token aleatório, é preso ao host (`__Host-` em HTTPS), e cada requisição confere a sessão no banco, então encerrar uma sessão, suspender alguém ou trocar a senha vale na hora. A sessão acaba com 24 horas sem uso ou 14 dias no total. As tentativas têm três limites: 30 por minuto por rede, 5 por minuto por conta e rede, e 50 por hora por conta. O limite por tenant do ADR-07 **não** foi criado, porque permitiria a um atacante trancar a agência inteira. O desafio antibot do ADR-07 fica para quando houver abuso real. As contagens vão para o banco (`CACHE_STORE=database` por padrão), porque na memória elas zerariam a cada reinício. Entradas, saídas, recusas e trocas de senha vão para a auditoria. O comando `user:password` gera uma senha e a mostra uma vez: é como o dono de uma agência nova entra, e a saída quando o e-mail falhar | ADR-01, ADR-07 | **Proposto** (o merge do PR aprova) |
| **EM-49** | P0 | **E-mail por SMTP, recuperação de senha e convites da equipe.** O operador escolhe qualquer provedor SMTP para a instalação inteira (`MAIL_*`); o Core escreve o conector, porque o framework não tem um, e nunca envia a senha sem criptografia para outra máquina. Sem serviço de e-mail, as telas avisam em vez de fingir que enviaram, e `mail:test` mostra a resposta do provedor. **O token dos links vai depois do `#`**, parte do endereço que o navegador não envia a servidor nenhum: a página o retira da barra e o envia no corpo, então ele não aparece em log do ERP, do proxy ou no `Referer`. O log de erros também deixa de gravar o caminho fora do ambiente local, o que resolve a pendência do EM-46. O banco guarda só o hash, e o token nasce no worker, então a fila também não o guarda. O link de senha vale 60 minutos e o de convite 7 dias, ambos uma só vez, e um novo cancela o anterior. O pedido de senha responde sempre igual, e a busca da pessoa acontece no worker, para que nem o tempo da resposta revele quem tem conta. Trocar a senha encerra as sessões daquela agência. Só convida quem tem `core.memberships.manage` e escopo `all`, e ninguém dá um papel com permissões que não tem. O convite traz de volta quem saiu, mas não desfaz uma suspensão. Senhas escolhidas têm no mínimo 12 caracteres, sem exigir símbolos. Limites: 5 links por hora por endereço, 10 pedidos por minuto por rede e 50 convites por hora por agência. `queue:work` sem `--queue` atende `critical-auth` e depois `default`. Ficam para depois: remetente por agência, `Reply-To`, `core.email_suppressions` e aviso de e-mail devolvido (ADR-07) | ADR-01, ADR-02, ADR-07 | **Proposto** (o merge do PR aprova) |
