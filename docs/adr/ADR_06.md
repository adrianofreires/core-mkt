# ADR-06: API Pública, Webhooks e Apps Externos

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Public API (`/api/v1/*`), Machine-to-Machine Auth (`api_client`), Outbound & Inbound Webhooks, External Apps (`iframe sandbox`)
- **Related ADRs:** ADR-01, ADR-02, ADR-03, ADR-04, ADR-05, ADR-07
- **Incorporated Amendments:** `EM-24`, `EM-25`, `EM-26`, `EM-27`, `EM-31`, `EM-33`, `EM-34`, `EM-80`, `EM-149`, `EM-150`, `EM-151`

## Context

Sob a licença proprietária do Core (`EM-80`), **Apps Externos** executando em processos independentes são a fronteira oficial que permite a agências e parceiros criarem conectores proprietários, integrações de mídia paga (Meta/Google Ads), automações (n8n/Zapier) e extensões comerciais sem depender da licença do Core nem recompilar a imagem Docker do ERP. Este ADR define o contrato dessa camada de borda.

## Decisions

### 1. API Pública (`/api/v1/*`) e Padrões de Contrato
- **Versionamento e ciclo de vida:** todas as rotas públicas nascem sob `/api/v1/*`, servidas no grupo `api` do framework (sem sessão, sem cookie e sem CSRF). Mudanças retrocompatíveis entram na mesma versão; quebras exigem `/api/v2/*` com aviso prévio via cabeçalhos `Deprecation` e `Sunset`.
- **Fronteira de domínio:** a API administrativa da agência responde apenas nos domínios `both` e `agency_only` (ou em um host dedicado de API, se configurado) — nunca exposta em domínios `portal_only`.
- **Especificação OpenAPI 3.1 viva:** o Core compõe o documento OpenAPI automaticamente a partir dos metadados que cada módulo ativo declara no SDK (rotas, escopos exigidos, schemas de entrada/saída e códigos de erro), refletindo exatamente o que foi compilado no `modules.yaml`.
- **Padrões obrigatórios de protocolo:**
  - **Erros padronizados:** formato JSON uniforme (*Problem Details* — tipo, título traduzível, status, `request_id` e mapa de validação por campo), nunca expondo *stack traces* ou nomes internos de tabela.
  - **Paginação por cursor (*keyset*):** mesmo padrão do `EM-16`, proibindo `OFFSET` ilimitado em coleções grandes.
  - **Concorrência otimista:** recursos mutáveis expõem `ETag` e aceitam `If-Match` (`EM-13`), retornando `412 Precondition Failed` em caso de edição simultânea.
- **Idempotência de escrita (`core.api_idempotency_keys`, `EM-27`):** toda operação crítica de criação ou ação financeira (`POST`) aceita o cabeçalho `Idempotency-Key`. O Core persiste `(tenant_id, actor_id, key, request_fingerprint_sha256, state: in_progress | completed, response_snapshot, expires_at)` com TTL padrão de 24h:
  - Mesma chave + mesmo payload ainda em execução → **`409 Conflict`** com `Retry-After`.
  - Mesma chave + payload diferente → **`422 Unprocessable Entity`** (evitando mascarar bug silencioso).
  - Mesma chave + concluído → devolve exatamente a resposta armazenada.

### 2. Autenticação Máquina-a-Máquina e o 4º Ator (`api_client`)
O Core adiciona **`api_client`** como quarto `actor_type` oficial (ao lado de `agency_member`, `client_user` e `guest_token`), mantendo o isolamento do ADR-01 sem misturar automações com sessões humanas:

| Modelo | Caso de Uso | Armazenamento e Escopo | Rotação e Revogação |
| --- | --- | --- | --- |
| **Tenant API Keys** (`core.api_keys`) | Scripts da agência, n8n, conectores de BI e integrações internas | Prefixo legível + hash criptográfico (segredo exibido uma única vez); vinculado ao `tenant_id`, lista explícita de escopos, `Data Scope` opcional, *allowlist* de IP opcional e expiração | Janela de rotação com 2 chaves ativas simultâneas e revogação imediata |
| **OAuth2 / Installable Apps** (`core.oauth_apps`, `core.app_installations`) | Apps parceiros, SaaS de terceiros e conectores de marketplace | `client_id` + segredo no cofre (`core.tenant_secrets`); suporta *Authorization Code + PKCE* e *Client Credentials* com tela explícita de consentimento de escopos e eventos | Revogação por agência invalida tokens de acesso, *refresh tokens* e assinaturas de webhook da instalação |

Regras de isolamento para `api_client`:
- **Mesmo RLS do PostgreSQL (`EM-34`):** o middleware de API injeta o contexto por transação exclusivamente via **`SELECT set_config(..., $1, true)`** (`app.current_tenant_id`, `app.actor_type = 'api_client'`, `app.current_app_id` e eventuais contas restritas do `Data Scope`). Nenhuma chave de API pode cruzar tenants ou desativar RLS.
- **Princípio do menor privilégio:** nenhum token recebe escopo curinga `*` por padrão; um módulo só responde à API quando o módulo está ativo no tenant **E** a chave/app possui o escopo exato daquela ação.
- **Acesso a anexos via API (`EM-26`):** `AttachmentAuthorizer` suporta `actor_type = 'api_client'`, validando escopos, `Data Scope`, `scan_status = 'clean'` e `core.tenant_quotas` (com limite de tamanho assinado na policy S3 para uploads multipart) antes de emitir URLs pré-assinadas.
- **Auditoria atribuída:** toda escrita via API grava `actor_type = 'api_client'` e o identificador da chave ou instalação no `core.audit_logs`.

### 3. Webhooks de Saída, Escopo, Confiabilidade e Defesa Anti-SSRF
Os webhooks de saída são alimentados diretamente pelo catálogo versionado de **`core.outbox_events`** (ADR-02), evitando que módulos reimplementem filas de entrega ou assinaturas:

- **Tabelas no `core`:**
  - `core.webhook_endpoints`: `tenant_id`, `installation_id` (opcional), `url`, `subscribed_events`, **`data_scope` / contas permitidas** (`EM-24`), `status` (`active`, `paused`, `paused_missing_secrets`, `disabled_by_circuit_breaker`), referência ao segredo de assinatura (no cofre do ADR-07) e `consecutive_failures`.
  - `core.webhook_deliveries` *(particionada/expirável)*: histórico de tentativas, status HTTP, latência, resumo truncado da resposta e `next_retry_at`.
- **Filtro obrigatório de `Data Scope` (`EM-24`):** o relay do Outbox valida o `party_id` e o escopo de cada evento contra o `data_scope` configurado no `webhook_endpoint` **antes** do *fan-out*, impedindo que integrações restritas à Marca A recebam eventos da Marca B ou de projetos privados.
- **Assinatura e anti-replay:** cabeçalhos com `event_id` único, `timestamp` UTC e assinatura **HMAC-SHA256** sobre `timestamp + payload` (janela temporal de ~5 minutos). Durante rotação de segredo, o endpoint assina temporariamente com a chave antiga e a nova em paralelo.
- **Defesa obrigatória contra SSRF:** aplicada no momento real do envio:
  1. Apenas `https://` em produção.
  2. Resolução DNS no instante da conexão bloqueando IPs privados, loopback, link-local, metadados de nuvem (`169.254.169.254`), faixas reservadas IPv4/IPv6 e nomes internos da rede Docker.
  3. Conexão direta ao IP validado (prevenindo *DNS rebinding*).
  4. Desativação de redirecionamentos automáticos (ou revalidação completa de cada salto).
  5. Timeouts curtos de conexão/leitura e limite estrito de bytes lidos da resposta.
- **Resiliência, controle de rajada e DLQ (`EM-31`):**
  - Entregas rodam na fila dedicada `webhooks` com **limite de concorrência e taxa por `(tenant_id, webhook_endpoint_id)`**, evitando derrubar o receptor em atualizações em lote.
  - Respostas **`429 Too Many Requests`** respeitam o cabeçalho `Retry-After` e **não** contam como falha de queda no *circuit breaker* (reservado a `5xx`/timeouts persistentes).
  - Eventos que esgotam retentativas vão para DLQ com reenvio manual no painel; módulos devem prever eventos de resumo em lote quando aplicável.

### 4. Webhooks de Entrada (*Inbound Webhooks*, `EM-25`)
Serviços externos (gateways de pagamento, provedores fiscais em *Country Packs*, Slack Actions e provedores de e-mail enviando *bounces*) não usam API Keys do ERP, mas assinaturas próprias:
- **Rota reservada de borda:** `/webhooks/in/{provider_or_module}/{endpoint_or_tenant_id}`.
- **Verificação na borda:** o Core (ou verificador registrado pelo módulo/pack no SDK) valida a assinatura criptográfica usando o segredo em `core.tenant_secrets` (ou segredo global de infraestrutura) e aplica janela anti-replay.
- **Deduplicação e enfileiramento rápido:** o Core registra `(provider, tenant_id, external_event_id)` em `core.inbound_webhook_events` (evitando reprocessamento duplicado), enfileira o payload bruto para o `worker` e responde **`202 Accepted`** imediatamente — sem executar lógica pesada de negócio na requisição HTTP.
- **Serviços que recebem dinheiro (`EM-149`):** `/webhooks/in/{serviço}/{conexão}`, no domínio da agência. O Core confere o segredo daquela conexão, guarda só o ID do aviso e marca a cobrança para o worker, que pergunta ao serviço o que aconteceu. Não guarda o payload, que tem dados de clientes, e responde `200`, porque o Asaas para de avisar quem responde outra coisa. Um aviso sobre uma cobrança de outro sistema é aceito e esquecido.
- **Devolução e contestação (`EM-150`):** os avisos de devolução e de contestação também só marcam a cobrança. Uma cobrança paga continua sendo perguntada uma vez por dia, por 180 dias, porque o cliente tem meses para contestar um cartão.
- **Avisos assinados (`EM-151`):** o Stripe cria o segredo de cada endereço de avisos, que o sistema guarda no cofre e nunca mostra. Cada aviso vem assinado com ele sobre o corpo e a hora. Mesmo assinado, ele só marca a cobrança, e por isso um aviso antigo enviado de novo não muda nada: o sistema pergunta ao Stripe o que vale agora.

### 5. Protocolo de Widgets Nível 2B (`iframe sandbox` + `postMessage`, `EM-33`)
Completa a fronteira visual do ADR-04 para extensões externas não auditadas:
- **Isolamento estrito:** o widget roda em `iframe` com `sandbox` restrito (sem acesso ao DOM, sem leitura de cookies do ERP e sem navegar a janela pai). `CSP frame-src` libera dinamicamente apenas as origens das instalações ativas daquele tenant.
- **Governança de slots de portal (`EM-33`):** widgets Nível 2B só podem ocupar slots do Portal do Cliente quando explicitamente aprovados sob a regra de **E lógico** (`EM-04`), nascendo desativados por padrão.
- **Handshake e renovação segura:** token de sessão de widget assinado e de curtíssima duração entregue via handshake pós-carregamento (com renovação silenciosa via `postMessage`, sem tokens na URL do `iframe`).
- **Ponte tipada e trava de *Preview* (`EM-33`):** o Shell valida sempre o `origin` exato da mensagem. Em `is_preview = true`, o Shell bloqueia ações mutáveis na ponte e qualquer chamada de volta à `/api/v1/*` feita com um token de widget emitido em preview é restrita a **somente leitura (`GET`)**.

## Security & Architecture Invariants
1. Nenhum módulo de negócio implementa autenticação de API, cliente HTTP de webhook de saída ou recepção não verificada de webhook de entrada por conta própria; tudo passa pelo Core e pelo SDK.
2. Nenhuma alteração de payload de evento já publicado (`*.v1`) pode remover ou mudar o tipo de campos existentes; quebras exigem nova versão (`*.v2`).
3. O CI inclui testes automatizados de bloqueio anti-SSRF, filtro de `Data Scope` em webhooks (`EM-24`), verificação/deduplicação de *Inbound Webhooks* (`EM-25`), colisão de `Idempotency-Key` (`EM-27`) e regressão do contrato OpenAPI.