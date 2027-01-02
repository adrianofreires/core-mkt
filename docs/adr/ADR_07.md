# ADR-07: Segredos por Tenant, Mídia Ativa, E-mail White-Label e Operação Multi-Tenant

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Secrets Management, Active Media Security, Session Hardening, White-Label Email, Multi-Tenant Operations, Backup & Observability
- **Related ADRs:** ADR-01, ADR-02, ADR-03, ADR-04, ADR-05, ADR-06
- **Incorporated Amendments:** `EM-25`, `EM-26`, `EM-28`, `EM-29`, `EM-30`, `EM-31`, `EM-32`, `EM-34`, `EM-35`, `EM-65`, `EM-67`, `EM-79`, `EM-84`, `EM-85`, `EM-86`, `EM-87`, `EM-88`, `EM-89`, `EM-91`, `EM-92`, `EM-93`, `EM-94`, `EM-95`, `EM-98`, `EM-100`, `EM-102`, `EM-107`, `EM-149`, `EM-150`, `EM-151`, `EM-153`, `EM-154`, `EM-155`, `EM-156`, `EM-157`

## Context

Para operar com segurança tanto em instalações *self-hosted* de agência única quanto em operação SaaS multi-tenant, o ERP precisa proteger credenciais sensíveis por tenant, neutralizar riscos de XSS em arquivos de mídia enviados por clientes, garantir entregabilidade de e-mails críticos (incluindo OTPs de links convidados) e evitar degradação por *noisy neighbor*.

## Decisions

### 1. Cofre de Segredos por Tenant e Criptografia em Repouso
Credenciais sensíveis (tokens de anúncios, chaves de gateways, senhas SMTP, segredos de webhook de entrada/saída, chaves MFA e credenciais OAuth/SSO) **nunca** são armazenadas em texto puro em `core.tenant_modules.config`:
- **Tabela `core.tenant_secrets` (com RLS forçado):** `tenant_id`, `namespace` (`core` ou `module_id`), `secret_key`, `key_version`, `encrypted_dek`, `ciphertext`, `nonce`, `rotated_at`, `updated_by`.
- **Criptografia por Envelope (*Envelope Encryption*):**
  - Chave mestra da instância (**KEK**, via ambiente ou KMS externo, versionada por `key_id`) protege chaves de dados (**DEK**) por registro/tenant.
  - Cifragem autenticada (AEAD, ex.: AES-256-GCM ou XChaCha20-Poly1305) vinculando `(tenant_id, namespace, secret_key)` como **AAD**, impedindo cópia cruzada entre tenants no banco.
  - **Rotação sem indisponibilidade:** job em background reencapsula apenas as DEKs ao introduzir nova KEK.
- **Contrato *Write-Only* no SDK e na UI:** campos sensíveis no `tenant_config_schema` são marcados como `write-only` e jamais retornam em props do Inertia, API, diffs do `core.audit_logs` ou exportações padrão de tenant.

- **Cofre de acessos do cliente (`EM-85`):** as senhas das contas dos clientes usam a mesma cifra, em `core.client_access_secrets`, com o acesso e o lugar da senha no AAD. É a única exceção ao *write-only*: a senha volta para quem tem a permissão, em uma resposta própria, depois da confirmação de identidade e com um registro que ninguém apaga. Nasce desligado (`CLIENT_VAULT`), e só quem responde pelo servidor o liga, sabendo que a revisão de segurança foi feita por inteligência artificial e não por uma empresa especializada (`EM-93`). `vault:rotate` passa todos os segredos para a primeira chave de `VAULT_KEYS`, reencapsulando só as DEKs, e pode parar e continuar.

- **Portal do Cliente (`EM-89`):** a senha de um contato vale só na agência que o convidou, e a sessão dele usa um cookie separado do da equipe. Fica fechado (`CLIENT_PORTAL`) até uma revisão externa de segurança.
- **Aprovação por link (`EM-91`):** fica atrás da mesma porta. O código tem 6 números, vale 10 minutos, é guardado só como hash e para depois de 5 erros; o link aceita 5 códigos por hora, e a rede tem limites próprios.
- **E-mails aos contatos (`EM-92`):** nunca trazem o que alguém escreveu, e o token de cada link vai depois do `#`. Por isso não há `List-Unsubscribe` de um clique, que exige o token no endereço. O link das escolhas não abre mais nada, e só mostra parte do e-mail da pessoa.
- **Cofre pelo portal (`EM-94`):** o portal só escreve no cofre. Nenhuma função que atende o portal abre um segredo, e enviar, trocar ou apagar pede o segundo fator do contato, com limite de 60 por hora. Depende das duas portas, `CLIENT_PORTAL` e `CLIENT_VAULT`.
- **Anúncios por e-mail (`EM-95`):** levam só o título e o link, saem 5 minutos depois do começo, e o sistema confere de novo, para cada pessoa, se o anúncio continua no ar e é para ela.
- **Notificações no navegador (`EM-98`):** a chave que assina as de cada agência fica no cofre, em `core.push`, e nasce no primeiro uso: é o único segredo que o Core escreve sozinho, e a policy só aceita esse. A mensagem vai cifrada para o navegador, sempre com o mesmo tamanho, e não tem nome, título nem texto. O endereço vem do navegador da pessoa, então o servidor só fala com os serviços conhecidos, por HTTPS, sem seguir desvios, e nunca escreve esse endereço em um registro.
- **Textos que o banco não aceita (`EM-100`):** o caractere zero e bytes fora do UTF-8 respondem 404 ou 422, sem registro de falha, e nunca são retirados do texto.

- **Chaves de serviços que recebem dinheiro (`EM-149`):** ficam em `core.tenant_secrets`, no namespace `core.gateway`, com o segredo dos avisos. Nenhuma página, log ou erro as mostra. Trocar ou guardar uma pede a confirmação da identidade, e o worker apaga a de um serviço desconectado depois de cancelar o que estava aberto nele. A chave só vai ao endereço fixo que o módulo declara, e nenhum redirecionamento é seguido.
- **Dinheiro que sai (`EM-150`):** devolver é o único pedido que tira dinheiro da conta da agência, e só para quem pagou. Ele pede `core.secrets.manage`, ver a fatura e a confirmação da identidade, e fica na auditoria. O pedido é gravado antes de o serviço ouvir dele e nunca é repetido, nem quando a resposta se perde. O número do cartão é digitado na página do serviço e nunca passa por este servidor.
- **Cartão guardado para as próximas cobranças (`EM-154`):** o número nunca passa por este servidor, que guarda só o código que o serviço deu, a bandeira e os quatro últimos dígitos. `core.gateway_agreements` guarda o que o cliente autorizou, com o valor máximo e a data, só o sistema lê e ninguém apaga. Quem abre a página da fatura por um link pode cancelar, e nunca lê o e-mail dos avisos. Quando a autorização acaba, ou a agência desconecta o serviço, o cartão é apagado lá antes de a chave sair daqui.
- **Autorização de Pix Automático (`EM-155`):** fica no banco do cliente e no Asaas, e aqui só o código dela. Cada autorização tem um cadastro próprio do cliente no Asaas, com nome, documento e e-mail, que é apagado se ele nunca pagar. Desligar aqui cancela a autorização no Asaas, e cancelar no banco desliga aqui. Enquanto o banco tem a ordem de pagar, a página não oferece outra forma, para ninguém pagar duas vezes.
- **Quem recebe (`EM-157`):** só quem gerencia os meios de pagamento, e acabou de confirmar quem é, muda o serviço que recebe cada forma. A mudança fica na auditoria. Um serviço escolhido que não pode cobrar um cliente não é trocado por outro.
- **Dados de contato enviados ao Asaas (`EM-153`):** o celular e o e-mail do contato principal só vão para o Asaas quando alguém pede a devolução de um boleto, porque só ela precisa deles, e a tela diz isso antes.
- **Script de um serviço de cartão (`EM-151`):** só a página de uma fatura (`/g/invoice`), e só quando a agência conectou um serviço com formulário próprio, aceita o script e os quadros dele, nos endereços fixos que o módulo declara. Nenhuma outra página muda. O número do cartão vai do quadro do Stripe para o Stripe: nem a nossa página nem o nosso servidor conseguem ler.

### 2. Segurança de Mídia Ativa e Endurecimento de Sessão

#### A. Defesa contra XSS em arquivos enviados por clientes e designers (`EM-29`)
Agências manipulam regularmente **`.svg`, `.pdf`, banners `.html` (HTML5), fontes e vídeos**:
- **Isolamento de origem no storage:** URLs pré-assinadas para `core.attachments` apontam sempre para um **domínio/origem separado da aplicação** (endpoint dedicado de S3/R2), impedindo execução de scripts no contexto de cookies/sessão do painel ou do portal. Desde o `EM-86`, o navegador só abre dentro da página o que o servidor reconheceu pelo conteúdo como imagem, PDF, vídeo ou áudio; todo o resto, inclusive SVG e HTML, só pode ser baixado. A única exceção é o logo em SVG na marca de um cliente (`EM-87`): o servidor o entrega em um endereço próprio, só para uma tag de imagem, onde um navegador não executa scripts, e com uma CSP que proíbe tudo (`sandbox`) para quem abrir o endereço direto.
- **Política de entrega e pré-visualização por tipo MIME (`EM-29`):**
  - Cabeçalho `X-Content-Type-Options: nosniff` obrigatório.
  - Formatos executáveis (`.svg`, `.html`, `.xml`, `.js`) são servidos para download com `Content-Disposition: attachment`, usando *thumbnails* rasterizados (PNG/WebP gerados pelo worker de mídia do `EM-06`) como prévia padrão.
  - **PDFs:** visualizados no `ApprovalWorkspace` sem execução de JavaScript embutido (renderizador seguro ou páginas rasterizadas pelo worker de mídia).
  - **Banners HTML5:** pré-visualização interativa permitida apenas em `iframe` hospedado na **origem isolada de storage** com `sandbox` rígido (sem `allow-same-origin` nem `allow-top-navigation`).
- **Fronteira explícita do Nível 2A:** bundles Vite em `/vendor/<namespace>/` compartilham a **mesma origem e DOM** do Shell React; portanto, ficam restritos a módulos auditados (`Core`, `Official` e `Verified Community`), nunca substituindo o `iframe sandbox` (Nível 2B) para extensões não confiáveis.

#### B. Ciclo de vida de sessão, *Step-Up* e SSO/OIDC (`EM-30`)
- **Registro de sessões ativas (`core.user_sessions`):** permite listar dispositivos e **revogar sessões imediatamente** ao trocar senha, redefinir 2FA, acionar *"Encerrar todas as sessões"* ou ao disparar **`core.membership.deactivated.v1`** (revogando simultaneamente sessões web e tokens OAuth daquele usuário naquela agência — `EM-30`).
- **Reautenticação (*Step-Up Auth*):** ações de alto impacto (alterar domínios customizados, conceder papel de administrador, gerar/rotacionar API keys, alterar SSO ou iniciar exportação/exclusão de tenant) exigem confirmação recente de senha, 2FA ou *passkey* (~10 minutos).
- **Proteção contra abuso em bordas públicas:** *rate limiting* em camadas (por IP, por e-mail/hash de token e por tenant) + desafio antibot plugável (Turnstile/hCaptcha configurável por driver) em `/auth/*` e `/g/*`.
- **SSO / OIDC por tenant (`core.tenant_sso_providers`, `EM-30`):** suporte a Google Workspace, Microsoft Entra e provedores OIDC corporativos, com opção de exigir SSO para `agency_member`, mecanismo auditado de emergência (*break-glass*) para o proprietário e **janela máxima de revalidação/inatividade** para sessões SSO (prevendo OIDC *Back-Channel Logout*).

### 3. E-mail Transacional White-Label e Entregabilidade (`EM-25`, `EM-28`)
O Core separa **prioridade** e **identidade de envio**:
- **Duas classes de disparo:**
  - **E-mail Crítico de Segurança (Core):** OTP de link convidado, verificação de e-mail, reset de senha, convites e alertas de segurança — fila prioritária `critical-auth`, não silenciável.
  - **E-mail Operacional (Módulos):** comentários, menções, lembretes e resumos — fila `default`, respeitando `core.notifications` (`EM-17`) e incluindo `List-Unsubscribe`.
- **Três níveis de envio por agência (`core.tenant_mail_senders`):**
  1. **Padrão da Plataforma:** envia pelo domínio da instância com nome da agência e `Reply-To`.
  2. **Domínio Próprio Verificado:** SPF/DKIM/DMARC autenticados via DNS sobre o provedor transacional da instância.
  3. **SMTP / Provedor Próprio (*BYO-SMTP*):** credenciais em `core.tenant_secrets`, sem uso silencioso de credenciais de outro tenant.
- **Fallback controlado e visibilidade de supressões (`EM-28`):**
  - Política configurável por agência em caso de falha do *BYO-SMTP*: *falha explícita* ou *fallback controlado para o domínio da plataforma* exclusivamente para a fila `critical-auth` (alertando imediatamente o administrador).
  - Ingestão de *hard bounces* e reclamações de spam via **Inbound Webhooks (`EM-25`)** alimentando `core.email_suppressions`. O status `bounced`/`suppressed` aparece diretamente nas telas de convites, links convidados e ficha do contato, com ação auditada de liberação após correção do endereço.

### 4. Operação Multi-Tenant: Modos de Implantação, Quotas e Pooling (`EM-34`, `EM-35`)
- **Dois modos oficiais de implantação:**
  - **`single_tenant` (Self-Hosted):** Control Plane (`admin.*`) desabilitado (gestão via CLI/painel local); exige apenas 1 domínio principal (+ 1 `portal_only` opcional), sem wildcard DNS obrigatório.
  - **`multi_tenant` (SaaS / Holding):** Control Plane ativo em host reservado; wildcard de subdomínios + On-Demand TLS para domínios customizados; lista de subdomínios reservados bloqueados no Core (`www`, `api`, `admin`, `app`, `portal`, `mail`, `auth`, `static`, `cdn`, `status`, `assets`, `billing`, `docs`).
- **Quotas e proteção contra *Noisy Neighbor* (`core.tenant_quotas`, `EM-26`, `EM-31`):** limites configuráveis por agência (cota total de storage validada *antes* da emissão de URL multipart + tamanho máximo assinado na policy S3, requisições/minuto na API pública, concorrência/taxa por endpoint de webhook e exportações simultâneas).
- **Separação de filas no `worker`:** no mínimo cinco classes com prioridades e limites por tenant: `critical-auth`, `default`, `webhooks`, `media-heavy` e `bulk-exports`.
- **Compatibilidade com PgBouncer e rota de `migrate` (`EM-34`, `EM-35`):**
  - Tanto `DATABASE_URL` (`erp_app`) quanto `DATABASE_MIGRATION_URL` (`erp_migrator`) fixam `search_path=framework`.
  - Consultas de `erp_app` usando `SELECT set_config(..., $1, true)` por transação são integralmente compatíveis com PgBouncer em modo *transaction pooling*.
  - Já o job `migrate` (`erp_migrator` com `db.Conn(ctx)` + `pg_advisory_lock`), recursos baseados em sessão (`LISTEN/NOTIFY`) e o **lock distribuído do `scheduler`** (caso use *advisory lock* do Postgres em vez de Redis) utilizam obrigatoriamente **conexão direta** ao PostgreSQL (ou *session pooling*), nunca *transaction pooling*.

### 5. Backup Consistente, Portabilidade e Observabilidade (`EM-32`)
- **Backup coordenado (Banco + Storage):** alinhar a retenção de versões/exclusão lógica no S3/R2 com a janela de *Point-in-Time Recovery* (WAL/PITR) do PostgreSQL, garantindo integridade referencial de `core.attachments` em restaurações. Anexos removidos logicamente só sofrem expurgo físico após o vencimento dessa janela.
- **Backup do banco fora do servidor (`EM-107`):** cada backup é cifrado com age antes de sair, para um armazenamento S3 próprio (`BACKUP_*`), que só o operador conhece. O servidor tem só a chave pública; a privada fica com quem responde por ele. O sistema nunca apaga um backup de lá: quem decide é o ciclo de vida do bucket.
- **Portabilidade de Tenant e estado pós-importação (`EM-32`):** pipeline assíncrono de exportação de tenant (manifesto + arquivos JSONL por schema via contrato opcional no SDK + índice/pacote de anexos, excluindo segredos cifrados por padrão). Ao importar um tenant em uma nova instância, módulos, *BYO-SMTP* e webhooks dependentes de segredos entram no estado explícito **`paused_missing_secrets`**, exibindo um checklist guiado de reconfiguração ao administrador sem quebrar o boot nem gerar alertas falsos.
- **Sondas de saúde e telemetria mínima:**
  - **`/up` (*Liveness*):** confirma apenas que o processo está vivo (sem depender de Postgres/Redis).
  - **`/ready` (*Readiness*):** valida PostgreSQL, Redis e compatibilidade da versão mínima do schema antes de receber tráfego.
  - **Métricas obrigatórias:** atraso/volume de `core.outbox_events`, profundidade e idade das filas por classe, webhooks em DLQ, erros por `module_id`, saturação do pool de banco e picos de falhas de autenticação/RLS.