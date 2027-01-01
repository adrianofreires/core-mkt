# Architecture Decision Records (ADRs)

Este diretório documenta as decisões arquiteturais fundamentais do **Core MKT** antes da implementação do código, garantindo alinhamento entre o time principal e contribuidores externos no GitHub.

## Decisões Globais Travadas

| Eixo | Decisão |
| --- | --- |
| **Nicho** | ERP multi-tenant para agências de marketing com Portal do Cliente ("por trás das cortinas") e Links Convidados |
| **Backend** | Laravel Go (`go.laravel.com v0.5.0`) + PostgreSQL 16+ |
| **Frontend** | React + TypeScript via Inertia e Vite |
| **Endereçamento** | Subdomínio e domínio próprio (portal na raiz em domínio `portal_only`), suportando modos `single_tenant` e `multi_tenant` |
| **UI de Módulos** | Modelo híbrido (7 Arquétipos declarativos + widgets Nível 2A via `/runtime/*.js` + Nível 2B em `iframe sandbox`) |
| **Integrações** | API pública `/api/v1/*` (OpenAPI 3.1), Webhooks de saída (anti-SSRF + `Data Scope`) e entrada (`/webhooks/in/*`), Apps Externos |
| **Distribuição** | Docker (imagem imutável única) com build extensível via `modules.yaml` |
| **Licença & Contribuições** | Proprietária, com o código público para leitura (`EM-80`), e CLA (Individual e Corporate/Entity) |
| **Idioma-fonte** | Inglês (`en`) para código, chaves de tradução e documentação pública, com i18n/RTL estrutural |

## Índice

| ID | Título | Escopo | Versão | Status |
| --- | --- | --- | --- | --- |
| [ADR-01](./ADR_01.md) | Tenancy por Domínio, Identidade Global e Portal do Cliente | `tenancy`, `identity`, `portal`, `rbac`, `guest_links` | `v1.2` | Accepted |
| [ADR-02](./ADR_02.md) | Modelo de Dados do Core (`core`) | PostgreSQL 16+, schemas, RLS, migrations, outbox, anexos | `v1.2` | Accepted |
| [ADR-03](./ADR_03.md) | Contrato de Módulos, SDK e Build Docker (`modules.yaml`) | Extensibilidade, `sdk/`, `module.json`, `EM-25`/`26`/`32`/`36`, certificação | `v1.2` | Accepted |
| [ADR-04](./ADR_04.md) | Arquitetura de UI, Design System Blindado, Slots de Extensão e i18n/RTL | React, Inertia, `@core-mkt/ui-kit`, tokens, `/runtime/*.js`, i18n/RTL | `v1.2` | Accepted |
| [ADR-05](./ADR_05.md) | Infraestrutura Docker, CI/CD e Governança (Licença + CLA) | Docker, GitHub Actions, regressão do Spike, licença, CLA | `v1.2` | Accepted |
| [ADR-06](./ADR_06.md) | API Pública, Webhooks e Apps Externos | `/api/v1/*`, `api_client`, OpenAPI, webhooks saída/entrada, Nível 2B | `v1.2` | Accepted |
| [ADR-07](./ADR_07.md) | Segredos por Tenant, Mídia Ativa, E-mail White-Label e Operação Multi-Tenant | Cofre AEAD, XSS/PDF/HTML5, sessões/SSO, e-mail, quotas, PgBouncer | `v1.2` | Accepted |
| [ADR-08](./ADR_08.md) | Versão do Laravel Go e Política de Atualização | Framework, dependências, CI | `v1.0` | Accepted |
| [Log](./amendments-log.md) | Registro de Emendas (`EM-01` a `EM-138`) | Rastreabilidade das Rodadas 1, 2 e Spike Técnico (`v1.2`) | `v1.2` | Applied |

## Como Propor um Novo ADR

Qualquer mudança estrutural no `internal/core/`, no `sdk/`, no modelo de dados base, no contrato do Design System ou na política de segurança exige um novo ADR antes do Pull Request de implementação:

1. Copie a numeração sequencial seguinte (`0008-<titulo-curto>.md`).
2. Inclua os campos de cabeçalho (`Status`, `Date`, `Scope`, `Related ADRs`).
3. Descreva o **Context**, as **Decisions** e os impactos em **segurança multi-tenant, Portal do Cliente, i18n/RTL e migrations**.
4. Abra um Pull Request para discussão com os mantenedores antes de marcar o status como `Accepted`.
