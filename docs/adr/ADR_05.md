# ADR-05: Infraestrutura Docker, CI/CD e Governança (Licença + CLA)

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Infrastructure, Docker, GitHub Actions, Licensing (`LicenseRef-Core-MKT`), Governance (`CLA`)
- **Related ADRs:** ADR-01, ADR-02, ADR-03, ADR-04, ADR-07
- **Incorporated Amendments:** `EM-02`, `EM-05`, `EM-06`, `EM-10`, `EM-11`, `EM-22`, `EM-35`, `EM-37`, `EM-53`, `EM-54`, `EM-55`, `EM-63`, `EM-73`, `EM-74`, `EM-80`, `EM-86`, `EM-107`

## Context

O ERP tem o código público para leitura no GitHub, sob licença proprietária (`EM-80`), com deploy em Docker tanto para uso self-hosted por agências quanto para operação SaaS multi-tenant, exigindo reprodutibilidade, segurança de *supply chain* e governança jurídica clara.

## Decisions

### 1. Topologia Docker e Imagem Imutável Única
O mesmo binário Go (Core + módulos selecionados + assets embutidos) executa papéis distintos conforme o comando de subida:
- **`proxy`:** Caddy/Traefik terminando TLS com emissão sob demanda validada pelo endpoint interno do Core (`core.tenant_domains`).
- **`app`:** servidor HTTP/Inertia/API *stateless* operando com role de banco restrito **`erp_app`** (`search_path=framework`, `EM-35`).
- **`worker`:** processa fila nativa (`jobs`), relay do `core.outbox_events` (`SKIP LOCKED`), lembretes, resumos e repetições (`EM-63`) e webhooks (também com **`erp_app`** e `search_path=framework`).
- **`scheduler`:** tarefas periódicas (réplica única ou lock distribuído), operando varreduras em UTC com filtro pelo fuso horário local de cada tenant (`EM-22`).
- **`migrate`:** job efêmero pré-deploy executando migrations (em ordem topológica com `pg_advisory_lock` em sessão dedicada `db.Conn(ctx)`, `EM-35`) e sincronização de catálogos exclusivamente com **`erp_migrator`** (`search_path=framework`), em conexão direta ao PostgreSQL.
- **Serviços de apoio:** `postgres` (PostgreSQL 16+), `redis` (cache/rate-limit/pub-sub), `storage` (versitygw no dev; S3/R2 em prod, com upload direto multipart pré-assinado), `mailpit` (somente dev) e `ssr` (opcional).
- **Processamento de mídia (`EM-06`):** geração de derivados pesados (*thumbnails*, *poster*, transcodificação de vídeo via `ffmpeg`) fica **fora da imagem *distroless*** principal — rodando como **worker opcional dedicado** ou **App Externo**, evitando inflar o binário e disputar CPU com o relay do Outbox.

Cuidados operacionais:
- **Pinagem do framework (`EM-37`):** baseline inicial travada em **`require go.laravel.com v0.4.0`**, substituída pela `v0.5.0` no ADR-08 (versão e checksums exatos em `go.mod`/`go.sum`), sem *floating tags* em pipelines e com atualizações isoladas em PR próprio sujeito à suíte de regressão arquitetural.
- **Observabilidade:** logs estruturados em `stdout`/`stderr` com `request_id`, `tenant_id` e `actor_type` (sem dados ocultos).
- **Onboarding local:** todo ambiente de desenvolvimento sobe com um único comando.

### 2. Build Multi-Stage (`modules.yaml`) e Supply Chain
1. Composição e validação do `modules.yaml` + geração automática do registro em `bootstrap/`.
2. Build do frontend do Core (Node/Vite); plugins híbridos já chegam com `dist/` pré-compilado.
3. Compilação do binário Go estático único embutindo versão, commit SHA, hash dos módulos e assets.
4. Imagem final mínima (*distroless* ou equivalente), usuário não-root, filesystem somente leitura.

Publicação multi-arquitetura (`linux/amd64` e `linux/arm64`) no GHCR com **SBOM**, assinatura de imagem e tags SemVer imutáveis em produção.

### 3. Portões de CI/CD (GitHub Actions) (`EM-37`)
1. **Estático e Fronteiras:** linters Go/TS e bloqueio de imports diretos de `core/` fora de `sdk/`.
2. **Manifesto e i18n:** validação JSON Schema do `module.json`, sintaxe ICU e cobertura do idioma-fonte `en`.
3. **Testes, Certificação e Regressão Arquitetural (Postgres real, `EM-37`):** migrations via `erp_migrator`, execução via `erp_app`, testes de RLS, isolamento A/B, **`agency_member` restrito (`Data Scope`, `EM-11`)**, **agregação sob RLS (`EM-10`)**, portal (`404`, `internal_only`, *Preview* somente leitura), **`guest_token` anti-bot/escopo (`EM-02`)**, **separação de canais Broadcast (`EM-05`)**, idempotência de boot e os **4 testes obrigatórios de regressão arquitetural**:
   - `TestRLSConcurrentIsolation` (50 goroutines, pool restrito, `-race`, `set_config`, *fail-closed*).
   - `TestTopologicalMigrationsAndAdvisoryLock` (timestamp invertido, rejeição de ciclo em `requires`, 2 runners simultâneos com `db.Conn(ctx)`, idempotência).
   - `TestRuntimeLeastPrivilege` (boot + sessão + fila com `erp_app` sem permissão de DDL e zero tabelas em `public`).
   - `TestWidgetLevel2ABuildAndCSP` (bundle do widget sem React empacotado + carregamento ESM via `/runtime/*.js` sob `script-src 'self'`).
4. **Blindagem de UI, RTL e A11y:** lint de tokens, propriedades lógicas RTL, orçamento de bundle Nível 2A, schemas de Arquétipos e acessibilidade.
5. **Segurança e Licenças:** varredura de CVEs, detecção de segredos, cabeçalhos de segurança em `/g/*`, `/runtime/*` e `/vendor/*`, e checagem de licenças que podem entrar em um programa proprietário.
6. **Build & Release:** imagem multi-arch, SBOM, publicação no GHCR e checklist *Expand & Contract*.

### 4. Licença Proprietária e Fronteira de Extensões
- **Core e alterações no repositório:** licença proprietária (`LICENSE`, `EM-80`). O código pode ser lido, e qualquer outro uso depende de permissão por escrito do dono. As versões anteriores continuam sob AGPL-3.0.
- **Módulos de Domínio em Go (`modules.yaml`):** compilados no mesmo binário, sob a licença do Core ou uma permissiva. GPL, LGPL e AGPL são recusadas, porque obrigariam a abrir o programa inteiro.
- **Apps / Integrações Externas (API + Webhooks):** processos independentes que podem manter licença proprietária.

### 5. Contribuições via CLA (Contributor License Agreement)
Foi escolhido **CLA** (em vez de apenas DCO) para que o dono possa licenciar o Core inteiro:
- **Dois formatos:** Individual CLA e Corporate/Entity CLA (baseados em modelo estilo Apache CLA, sujeitos a revisão jurídica antes da abertura pública a PRs externos).
- **Verificação automatizada:** bot de CLA no GitHub Actions exigindo aceite único por versão do termo.
- **Marca separada do código:** nome e logotipo oficial protegidos à parte via política de marca e arquivo `NOTICE`.
- **Versionamento:** cada versão do CLA é arquivada no repositório; revisões futuras aplicam-se apenas a novos PRs.

### 6. Governança e Selos de Confiança
- Arquivos obrigatórios na raiz: `LICENSE` (proprietária), `NOTICE`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `GOVERNANCE.md` e `SECURITY.md` (canal privado de divulgação de vulnerabilidades).
- Idioma oficial do repositório em **inglês**; traduções regionais (`pt-BR`, etc.) vivem na camada de i18n.
- Selos do diretório de módulos: **`Core`**, **`Official`**, **`Verified Community`** e **`Community`**.
- Evolução sob SemVer com janela de depreciação de ao menos uma release *minor* antes de remoções em *major*.