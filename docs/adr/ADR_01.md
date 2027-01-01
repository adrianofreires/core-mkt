# ADR-01: Tenancy por Domínio, Identidade Global e Portal do Cliente

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Core (`tenancy`, `identity`, `portal`, `rbac`, `guest_links`)
- **Related ADRs:** ADR-02, ADR-03, ADR-04, ADR-05
- **Incorporated Amendments:** `EM-02`, `EM-03`, `EM-04`, `EM-10`, `EM-11`, `EM-34`, `EM-65`, `EM-80`, `EM-83`, `EM-84`, `EM-85`, `EM-88`, `EM-89`, `EM-90`, `EM-91`, `EM-92`, `EM-94`, `EM-95`, `EM-98`, `EM-100`, `EM-111`, `EM-112`, `EM-113`, `EM-117`, `EM-147`, `EM-148`

## Context

O ERP é voltado para agências de marketing em modelo multi-tenant e proprietário (`EM-80`), exigindo:
- Isolamento rígido entre agências (`tenants`), entre clientes (`party_id`) e dentro da própria equipe da agência (`Data Scope`).
- Suporte a white-label por subdomínio e domínio próprio.
- Um Portal do Cliente ("por trás das cortinas") com controle granular do que cada conta cliente pode visualizar.
- Suporte a links convidados sem senha (*capability tokens*) para aprovações e aceites pontuais.
- Capacidade de um profissional ou cliente participar de múltiplas agências sem duplicar contas.

## Decisions

### 1. Endereçamento e Resolução de Tenant por Domínio
O Core não fixa uma URL única por agência. Cada `tenant` possui domínios verificados em `core.tenant_domains`, cada um com um `host_scope` explícito:

- **`both` (Modo Unificado):** serve equipe da agência e clientes no mesmo host, separados por caminho (`/app/*` e `/portal/*`).
- **`agency_only` (Modo Separado — Agência):** atende exclusivamente membros internos da agência.
- **`portal_only` (Modo Separado — Portal):** atende exclusivamente usuários do Portal do Cliente e links convidados, com as mesmas rotas `/portal/*` do modo unificado, e a raiz leva a elas (`EM-89`).

Regras de borda e roteamento:
- **Rotas reservadas no Core:** `/auth/*`, `/api/*`, `/vendor/*`, **`/runtime/*`** (`EM-36`), `/preview/*`, **`/g/*`** (`EM-02`), `/up`, **`/ready`**, `/account/*` e `/settings/*`.
- **Assinar por um link (`EM-111`):** `/g/sign` é de quem assina um documento sem ter conta. O token fica depois do `#`, e cada pedido pergunta de novo ao banco se o link ainda vale. Um link que parou, venceu ou é de outra versão não diz nada sobre o documento. Abrir a página não muda nada. O código por e-mail é escolha da agência, para abrir, para assinar ou para aprovar uma peça.
- **Domínios canônicos:** cada agência mantém dois ponteiros obrigatórios (`primary_agency_domain` e `primary_portal_domain`) usados para gerar links em e-mails, convites, webhooks e notificações fora do ciclo HTTP.
- **Anti-spoofing de Host:** qualquer `Host` não ativo/verificado recebe `404` genérico.
- **Rota fora do escopo:** acessar `/app/*` em um host `portal_only` (ou vice-versa) responde `404 Not Found` imediatamente, antes de qualquer checagem de permissão.
- **Cookies *host-only*:** sessões e tokens CSRF nunca usam wildcard de subdomínio; a sessão fica estritamente presa ao host atual.
- **Control Plane:** em deployments SaaS multi-tenant, um host reservado (ex.: `admin.seu-erp.com`) opera fora da tabela de tenants para provisionamento e observabilidade da instância.

### 2. Identidade Global, Vínculos (`Memberships`) e Ator Convidado (`EM-02`, `EM-11`)
Autenticação e vínculo organizacional são desacoplados, reconhecendo três tipos de ator (`actor_type`):
1. **`agency_member`:** membro interno da agência vinculado a um `Membership` sem `party_id` obrigatório.
2. **`client_user`:** contato externo autenticado vinculado obrigatoriamente a uma `party_id` dentro da agência.
3. **`guest_token` (`EM-02`):** ator restrito por *capability token* de escopo mínimo para um único recurso (`tenant_id`, `party_id`, `module_id`, `resource_type`, `resource_id`), sem abrir o Portal do Cliente inteiro.

Estrutura de acesso:
- **`User` (global):** identidade única por e-mail, verificação de e-mail, idioma e fuso preferidos.
- **Senha (por agência, `EM-44`):** a mesma pessoa pode ter uma senha em cada agência, em `core.user_credentials`. Trocar, redefinir ou vazar a senha em uma agência não afeta as outras. A redefinição vale só para a agência do domínio em que foi pedida e revoga apenas as sessões dela.
- **`Membership` (por tenant):** liga `user_id` + `tenant_id` + `actor_type` + `party_id` + `role_id` + **`data_scope`** (`EM-11`).
- **`Role` e `Permission`:** cada papel e permissão carrega um escopo explícito (`agency` ou `portal`). É estruturalmente impossível atribuir uma permissão interna da agência a um papel de portal.
- **Escopo de acesso intra-agência (`Data Scope`, `EM-11`):** para suportar freelancers, squads dedicados e projetos confidenciais dentro da própria agência, cada papel ou vínculo interno define um escopo: `all` (toda a carteira), `assigned_accounts` (apenas contas clientes alocadas), `assigned_records` (apenas projetos/registros alocados) ou `own_only`.

### 3. Links Convidados sem Senha (`guest_token`, `EM-02`)
Permite aprovações ou aceites pontuais (ex.: link enviado no WhatsApp) sem obrigar o convidado a criar senha:
- **Trava por conta cliente:** política global `core.guest_links.enabled` (padrão `false`). Contas que exigem login/2FA podem desativar links convidados individualmente.
- **Troca segura do token bruto:** `GET /g/{token}` exibe apenas uma tela neutra de abertura (sem metadados do cliente e sem consumir `use_count` ou disparar OTP, defendendo contra *link unfurling* de WhatsApp/Slack/scanners). Apenas o `POST` de confirmação humana cria a sessão restrita em cookie *host-only* (`HttpOnly`, `Secure`, `SameSite=Lax`) e redireciona para `/g/s/{link_id}`.
- **OTP opcional por link:** para ações sensíveis (como `approve` ou aceite contratual), a agência pode exigir verificação por código temporário enviado ao `recipient_email`.
- **Proteções de borda:** `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex, nofollow`, `Cache-Control: no-store` e *rate limiting* por IP e hash do token.
- **O que existe (`EM-91`):** a aprovação de peças por link. O token vai depois do `#` (`/g#…`) e nunca chega ao servidor em um endereço. O link é de um contato, o código por e-mail é sempre obrigatório, e a trava `core.guest_links.enabled` precisa estar ligada na agência **e** no cliente. O navegador fica com uma sessão de até 12 horas (`core.guest_sessions`), que só alcança o que espera uma resposta daquele contato.

### 4. Matriz de Transparência do Portal (Regra de **E Lógico**, `EM-04`, `EM-10`)
Qualquer dado ou ação só é exposto/executado no Portal do Cliente quando **todas** as condições abaixo forem verdadeiras simultaneamente:

> **`módulo ativo no tenant`** **E** **`política de portal habilitada` (`core.portal_policy_values`)** **E** **`permissão do papel concedida` (ou ação em `allowed_actions` no `guest_token`)** **E** **`registro = 'client_visible'`** (com hierarquia ancestral igualmente visível).

Regras adicionais:
- **Quem entra (`EM-89`):** só um contato que a agência convidou, por cliente, em `core.portal_accesses`. O Core confere esse acesso, o cliente e a porta do servidor (`CLIENT_PORTAL`) a cada requisição, e as páginas nunca recebem o cliente pelo endereço: quem diz é a sessão.
- **O que aparece (`EM-90`):** projetos e tarefas nascem internos, e uma pessoa mostra cada um àquele cliente. As políticas do módulo, para o ator `client_user`, exigem a marca no registro **e** no projeto dele, então uma tarefa interna não entra em lista, busca, total nem endereço.
- **O que ele aprova (`EM-91`):** só a versão que a equipe aprovou e enviou. A resposta é do contato, nunca da empresa, e ninguém a muda: nem a agência, nem o Core.
- **O que ele recebe (`EM-92`):** avisos no portal e e-mails só do que ele vê naquele momento. O sistema confere o acesso, a área e o registro de novo, como o contato, quando o e-mail sai e quando o aviso é lido, então perder o acesso vale também para o que já estava na fila.
- **Os acessos dele (`EM-94`):** o contato com a área envia, troca e apaga as senhas das contas da empresa, e nunca lê uma de volta. Precisa do segundo fator para isso. Só vê os acessos que a equipe mostrou, pediu ou que o próprio cliente enviou.
- **Os dados da empresa (`EM-117`):** o contato com a área `company` lê os dados que a agência tem da empresa, confirma que estão certos ou pede a correção. Ele nunca muda nada: alguém da equipe que pode editar o cliente decide campo por campo, e o cliente lê a resposta. O contato vê um campo personalizado só quando a agência o mostra no portal, e nunca vê a equipe, a origem, os grupos nem as notas.
- **Os canais do cliente (`EM-147`):** o contato com a área `company` vê, na mesma página, os canais que a agência mostra. Quando a agência deixa, ele adiciona e muda canais na hora, sem aprovação, e a equipe recebe um aviso. Ele só exclui o que um contato adicionou, e nada diz a ele que existe um canal interno.
- **A página da fatura (`EM-148`):** `/g/invoice` abre com um token depois do `#`, sem código, e mostra uma só fatura. Um link que não vale não diz nada sobre ela. A cada pedido, o Core confere de novo o link, `CLIENT_PORTAL` e se a fatura ainda é daquele cliente. Abrir não muda nada: só o navegador, com a página na tela, avisa que alguém a abriu.
- **Anúncios (`EM-95`):** a agência escolhe para quem é cada um, na equipe e nos clientes, e a pessoa vê só o que é para ela naquele momento. O contato não sabe quem escreveu, para quem mais é, nem que existe outro. Quem não vê todos os clientes não escreve para eles, nem sabe do que foi escrito.
- **Notificações no navegador (`EM-98`):** são da pessoa e do navegador, na equipe e no portal, e param quando ela sai, troca a senha ou perde o acesso. Quem entra em nome de vários clientes ouve sobre todos, e o clique troca de cliente antes de abrir. A prévia não liga nenhuma.
- **Fim de um acesso (`EM-100`):** sair de um link e trocar o e-mail do contato encerram a sessão no servidor, e a prévia do portal confere a cada página se a pessoa ainda vê o cliente. Trocar o e-mail na ficha não muda a conta do contato no portal, e a tela avisa.
- **Consistência hierárquica e agregações (`EM-10`):** nenhum registro filho `client_visible` (subtarefa, comentário, anexo) pode vazar no portal quando seu registro-pai estiver `internal_only`. Contadores e barras de progresso do portal são calculados exclusivamente sobre o conjunto visível ao cliente.
- **Troca confirmada em links multi-marca (`EM-03`):** quando um contato com acesso a múltiplas marcas (ex.: Marcas A e B) está logado na Marca A e abre um link direto da Marca B, o Core exibe uma tela intermediária explícita de confirmação de troca de marca (nunca troca silenciosamente e nunca retorna `404` seco).
- **Anti-vazamento de existência:** quando o usuário não tem acesso ao registro em nenhuma marca (ou o registro é `internal_only`), o sistema responde **`404 Not Found`** (nunca `403 Forbidden`).

### 5. Modo "Ver como Cliente" (*Portal Preview*)
Permite que gestores com permissão `core.portal.impersonate` validem a visão real do cliente (ou de um link convidado):
- **Modos:** simular perfil padrão da **Conta Cliente**, simular um **Contato Específico** ou pré-visualizar um **Link Convidado** (sem consumir `use_count`).
- **Ponte segura entre domínios:** o painel da agência gera um token criptográfico efêmero (uso único, TTL de 1 minuto) em `core.handoff_tokens`. O `primary_portal_domain` consome e invalida o token, abrindo uma sessão temporária dedicada (~30 min) sem afetar a sessão original do gestor.
- **Somente leitura real:** requisições mutáveis (`POST`, `PUT`, `PATCH`, `DELETE`) em rotas de módulos são recusadas automaticamente pelo middleware do Core e por política restritiva no PostgreSQL quando `is_preview = true`.
- **Fidelidade RLS e auditoria oculta:** o banco executa sob `actor_type = 'client_user'` e `client_account_id` do alvo, enquanto `impersonator_user_id` trafega apenas em metadados ocultos para `core.audit_logs`.
- **Blindagem contra efeitos colaterais:** nenhuma navegação no preview gera recibos de leitura, atualiza `last_seen_at`, dispara notificações/webhooks de atividade ou inclui o gestor em canais de presença.

### 6. Ciclo de Vida do Contexto e Isolamento em Profundidade
- **HTTP:** o middleware do Core resolve `Host` → autenticação/`guest_token` → `membership`/`data_scope` → escopo (`agency` vs. `portal` vs. `guest`) → módulo ativo → permissão, gravando tudo em chave privada de `context.Context`.
- **Banco (PostgreSQL RLS, `EM-34`):** o Core aplica as variáveis de contexto por transação exclusivamente via **`SELECT set_config(..., $1, true)`** (com `is_local = true`, evitando `SET LOCAL` parametrizado que é rejeitado pelo protocolo `pgx`): `app.current_tenant_id`, `app.actor_type`, **`app.current_membership_id`** (`EM-11`), `app.current_party_id`, `app.is_preview`, e **`app.current_resource_id` / `app.guest_module_id`** (`EM-02`).
- **Filas e Logs:** `tenant_id`, `actor_type` e `client_account_id` são propagados para logs estruturados e jobs; `impersonator_user_id` vai apenas nos metadados ocultos. Workers recusam executar jobs sem escopo de tenant (exceto rotinas explícitas do Core).
- **Navegador (Inertia):** histórico criptografado por padrão, com limpeza imediata no logout, na troca de empresa cliente e ao encerrar o *Portal Preview*.

## Security Invariants
1. `tenant_id` e `client_account_id` jamais são lidos do input do cliente; vêm exclusivamente do contexto resolvido pelo Core.
2. Padrão fechado (*Secure by Default*): tabelas com RLS forçado, anexos como `internal_only`, links convidados e políticas de portal desativados até ativação explícita.
3. Respostas do portal e de links convidados nunca serializam diretamente a entidade completa do banco; passam por projeção/DTO explícito.
4. Anexos são entregues apenas via URLs pré-assinadas curtas (`private, no-store`) após validação das travas de visibilidade, `scan_status = 'clean'` e `AttachmentAuthorizer`.
5. Canais em tempo real exigem prefixo de `tenant_id`, separação por escopo (`agency` vs. `portal` vs. `guest`) e revalidação de acesso ao registro.
6. Consultas autenticadas sem escopo de tenant falham imediatamente em vez de retornar dados vazios ou globais.