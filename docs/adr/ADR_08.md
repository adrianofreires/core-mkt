# ADR-08: Versão do Laravel Go e Política de Atualização

- **Status:** Accepted (o merge do PR que inclui este arquivo é a aprovação)
- **Date:** 2026-12-23
- **Scope:** Framework, Dependências, CI
- **Related ADRs:** ADR-02, ADR-03, ADR-05
- **Substitui:** a versão fixada pelo `EM-37` (`v0.4.0`). As demais regras do `EM-37` continuam valendo.

## Context

O projeto continua com o Laravel Go. A dúvida era ficar na `v0.4.0` (2026-12-16) ou passar para a `v0.5.0` (2026-12-22). O framework está antes da `1.0`: as duas versões têm mudanças que quebram compatibilidade e saíram com seis dias de diferença.

### O que foi testado

| Teste | `v0.4.0` | `v0.5.0` |
| --- | --- | --- |
| Compilação e `go vet`, sem mudar código nosso | Passa | Passa |
| Testes unitários, de arquitetura (PostgreSQL 16) e de funcionalidade | Passa | Passa |
| Migrations do framework em banco vazio, no schema `framework` e fora do `public` | Passa | Passa |
| Aplicativo no ar como `erp_app` (`/` e `/up`) | 200 | 200 |
| Mesmas rotas e mesma página inicial | Referência | Iguais |
| Conexão derrubada logo após o `COMMIT` de `rls.WithTenantTx` | Erro, 1 gravação | Erro, 1 gravação |

As mudanças que quebram compatibilidade na `v0.5.0` (`Mailable.Build`, `Notification.Messages` e `Input.Mismatches`) não atingem o projeto, que ainda não usa e-mail, notificações nem essa validação.

### O que muda de verdade

- **Ganho:** suporte a vários idiomas em telas, e-mails, filas e mensagens do próprio framework. O ERP é neutro em relação a país, e na `v0.4.0` isso teria de ser construído por nós.
- **Ganho:** limite de tentativas de login por rede IPv6 `/64`, que dificulta contornar o bloqueio trocando de endereço.
- **Risco:** fora de transação, o framework repete uma vez a consulta quando a conexão cai, **inclusive gravações**. Segundo o guia oficial, se o banco já tinha gravado, a repetição pode gravar duas vezes. A nossa simulação não reproduziu a duplicação, mas o código do framework confirma a repetição.
- **Risco:** a versão tem um dia de vida e pouco uso real.

## Decisions

1. **Adotar `go.laravel.com v0.5.0`**, com versão e checksums exatos. Atualizar agora custa quase nada, porque o projeto usa pouco do framework e não há versão publicada. O custo cresce a cada tela, e-mail e notificação.
2. **Toda gravação de negócio acontece dentro de transação**, pelas funções de `internal/core/rls`. Dentro de transação o framework não repete a consulta. Gravação que não pode se repetir também precisa de índice único ou `Idempotency-Key`.
3. **Política de atualização enquanto o framework estiver antes da `1.0`:**
   - uma versão por vez, em PR próprio, com o guia oficial de atualização lido e a suíte completa verde;
   - antes da primeira versão publicada do ERP, avaliar cada nova versão ao fim do milestone em andamento;
   - depois dela, esperar pelo menos 14 dias, exceto para correção de segurança.
4. **O core não depende do framework.** `sdk/` e `internal/core/` continuam sem importar `go.laravel.com`, e o CI bloqueia essa dependência. É o que mantém viável trocar de framework.

## Impactos

- **Segurança multi-tenant:** nenhuma mudança. O isolamento está no PostgreSQL e em `internal/core/rls`, fora do framework.
- **Portal do Cliente:** nenhuma mudança.
- **i18n/RTL:** o framework passa a ter um formato próprio de tradução. O ADR-04 exige ICU MessageFormat. Resolvido em `EM-47`: o formato do framework fica só para as mensagens dele.
- **Migrations:** nenhuma migration nova.

## Como voltar atrás

Reverter o PR restaura a `v0.4.0`, pois nenhum código passa a depender da `v0.5.0`. Isso deixa de valer quando o projeto usar um recurso exclusivo dela.
