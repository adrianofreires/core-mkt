# Design System — Calma Operacional (`v1.0`)

- **Status:** Accepted (`v1.0`)
- **Date:** 2026-12-22
- **Scope:** `@core-mkt/ui-kit`, 3 Shells, 7 Arquétipos Oficiais, White-Label OKLCH, i18n/RTL, Acessibilidade e Portões de CI
- **Related ADRs:** ADR-01, ADR-02, ADR-03, ADR-04, ADR-05, ADR-06, ADR-07 (`v1.2`)

---

## 1. Filosofia: Calma Operacional

O Design System do **Core MKT** traduz a clareza silenciosa de ferramentas desktop de precisão (inspirado na filosofia de design da Apple, sem mimetismo de sistema operacional) para a realidade de um ERP multi-tenant usado 8 horas por dia por equipes de agência e pontualmente por clientes no Portal.

### Princípios Inegociáveis
1. **Deferência ao conteúdo:** a moldura (sidebar, topbar, abas) recua em contraste para que entregas, criativos, cronogramas e dados financeiros sejam os protagonistas.
2. **Hierarquia por espaço, tipografia e luminância:** em vez de empilhar cards com bordas grossas e sombras pesadas, separamos camadas com degraus sutis de cinza puro neutro e divisórias *hairline* (`1px`).
3. **Revelação progressiva:** ações secundárias por linha ou card permanecem ocultas em repouso e aparecem apenas no *hover*, foco de teclado ou menu contextual.
4. **Sem glassmorphism sobre dados densos:** efeitos translúcidos ficam restritos a superfícies flutuantes efêmeras (*Command Palette*, cabeçalho *sticky* do Portal), preservando legibilidade em tabelas e compatibilidade com qualquer marca *white-label*.

---

## 2. Arquitetura de Atenção (Orçamento de 4 Níveis)

Para impedir que tudo na interface vire notificação e falsa urgência, toda sinalização visual deve se enquadrar em um destes 4 níveis:

| Nível | Natureza | Tratamento Visual | Exemplos |
| --- | --- | --- | --- |
| **0 — Silêncio** | Estado normal / esperado | **Zero cor.** Texto secundário ou ausência de ícone | Tarefa "Em andamento", fatura "A vencer", anexo "Limpo", registro `internal_only` |
| **1 — Contexto Passivo** | Metadado útil sob leitura | Ponto discreto (`6px`) ou tag dessaturada | "Visível ao cliente", "Em revisão", filtro ativo, código de moeda |
| **2 — Fila Acionável** | Pede decisão, sem interromper | Superfície em tinta suave (*tinted*) ou contador tabular neutro | "3 criativos aguardando aprovação", tarefa atribuída para hoje |
| **3 — Interrupção Real** | Exceção crítica ou risco | Cor semântica de alto contraste ou barra fixa persistente | SLA vencido, falha de webhook/e-mail `bounced`, erro `412`, barra de *Portal Preview* |

### Regras Operacionais Anti-Ruído
- **Silêncio como padrão de visibilidade:** registros `internal_only` não exibem etiqueta repetitiva em listas; apenas itens `client_visible` carregam o micro-indicador em `--status-portal`.
- **Zero bolinhas vermelhas na sidebar para rotina:** contadores de navegação usam números tabulares em `--text-tertiary`. Vermelho fica restrito a falhas reais ou SLA estourado.
- **Um único botão primário por tela, drawer ou modal:** ações secundárias usam variante `Secondary` ou `Ghost`.
- **Toasts apenas para eco da própria ação:** eventos de colegas ou webhooks nunca disparam toasts intrusivos — vão silenciosamente para a Central do Sino (`core.notifications`).

---

## 3. Fundações Visuais

### 3.1 Superfícies, Texto e Bordas (Cinza Puro Neutro)
Base estritamente **acromática** (sem subtom azulado nem amarelado) para coexistir sem conflito com qualquer cor de *white-label*. No modo escuro, evitamos `#000000` absoluto para prevenir *halation* e diferenciamos camadas elevadas por luminosidade + borda superior sutil (`rgba(255,255,255,0.10)`).

| Token Semântico | Papel na Interface | Claro (Ref.) | Escuro (Ref.) |
| --- | --- | --- | --- |
| `--surface-canvas` | Fundo estrutural (sidebar, moldura externa) | `#F6F6F6` | `#111111` |
| `--surface-base` | Folha de trabalho principal (listas, detalhes, formulários) | `#FFFFFF` | `#181818` |
| `--surface-subtle` | Hover de linhas, cabeçalhos, campos inativos, *skeletons* | `#F0F0F0` | `#202020` |
| `--surface-elevated` | Drawers, popovers, dropdowns, *Command Palette* | `#FFFFFF` | `#242424` |
| `--border-subtle` | Divisórias internas e linhas de tabela (*hairline* `1px`) | `rgba(0,0,0,0.07)` | `rgba(255,255,255,0.08)` |
| `--border-strong` | Inputs, botões secundários, foco neutro | `rgba(0,0,0,0.15)` | `rgba(255,255,255,0.16)` |
| `--text-primary` | Títulos, dados principais, valores monetários | `#171717` | `#F2F2F2` |
| `--text-secondary` | Metadados, subtítulos, colunas auxiliares | `#616161` | `#A3A3A3` |
| `--text-tertiary` | Placeholders, timestamps antigos, rótulos de grupo | `#6B6B6B` | `#8C8C8C` |

Todo texto tem contraste de pelo menos `4.5:1` sobre cada superfície, nos dois temas, inclusive o terciário e o dos estados sobre o seu próprio fundo suave (`EM-75`). `web/ui-kit/tokens.test.ts` calcula cada par, e `scripts/check-themes.mjs` abre as telas nos dois temas.

**Atrás do logo de um cliente (`EM-87`):** `--logo-on-light` e `--logo-on-dark` não mudam com o tema, porque cada versão do logo foi feita para um dos fundos. As cores da marca de um cliente são conteúdo, não interface: aparecem só como faixa ou amostra, sem texto por cima.

O tema é de cada pessoa: claro (o padrão), escuro ou igual ao do aparelho. O servidor já escreve o tema em `<html data-theme>`, então a página não pisca.

### 3.2 Motor de White-Label Seguro em OKLCH (Regra 90 / 8 / 2)
- **90% neutro:** fundos, textos e divisórias. O sistema permanece íntegro mesmo monocromático.
- **8% cor da agência (contida):** a agência informa uma cor primária em `core.tenants.branding`, ou duas para um degradê (`EM-101`), sem CSS livre. Sem cor configurada, `--accent-solid` assume grafite/preto neutro (`#171717` no claro / `#F2F2F2` no escuro).
- **2% semântica de exceção:** sucesso, atenção, erro e fronteira de portal.

#### Regra de Contraste Perceptivo e Auto-Calibração (OKLCH + WCAG 2.1 AA)
Para evitar o problema clássico do WCAG 2.1 em verdes e laranjas médios (onde texto preto atinge contraste matemático `≥ 4.5:1`, mas resulta em leitura pesada sobre fundo saturado), o servidor Go calcula os 4 tokens derivados antes da hidratação (zero FOUC em `app.html`) seguindo um limiar perceptivo em OKLCH:

1. **Cores genuinamente claras ou neon (`L ≥ 0.72` em OKLCH — ex.: `#19EFC7`, verde-lima, amarelo):** preservam o matiz/luminosidade originais em `--accent-solid` e recebem `--accent-on-solid: #111111` (contraste nítido tipicamente `> 10:1`).
2. **Cores médias e escuras (`L < 0.72` em OKLCH — ex.: verde esmeralda `#059669`, laranja médio, azul vibrante):** travam `--accent-on-solid: #FFFFFF` e reduzem gradualmente a luminosidade `L` do `--accent-solid` (preservando o matiz `H` original da marca) até atingir contraste **≥ 4.5:1 no WCAG 2.1** (ex.: `#059669` calibra automaticamente para `#047857`, `5.48:1`).
3. **`--accent-soft`:** tinta suave (~10% opacidade no claro / ~15% no escuro) para item ativo da sidebar e chips selecionados.
4. **`--accent-text`:** versão ajustada em `L` sobre `--surface-base` garantindo contraste mínimo `4.5:1` em claro e escuro.
5. **`--accent-fill` e `--accent-on-fill` (`EM-101`):** o fundo dos botões principais e do símbolo, que é a cor única ou o degradê a 135° entre as duas, e o texto sobre ele, com `4.5:1` em todo o caminho. Use com `[background:var(--accent-fill)]`, porque `bg-[...]` não aceita um degradê. O que é fino (links, bordas, foco, marcadores) usa só `--accent-solid`.

### 3.3 Paleta Semântica de Estados
- **`--status-positive`** (verde esmeralda contido): aprovações concluídas, faturas pagas, integrações saudáveis.
- **`--status-warning`** (âmbar quente): ajustes solicitados, prazos próximos, estado `paused_missing_secrets`.
- **`--status-danger`** (vermelho carmim sóbrio): SLA vencido, falha de webhook, e-mail `bounced`, ações destrutivas.
- **`--status-info`** (azul neutro): avisos neutros do sistema e processamento ativo.
- **`--status-portal`** (índigo/violeta calmo — **exclusivo**): reservado estritamente à fronteira *Agência ↔ Cliente* (selo `client_visible`, compositor de comentário visível ao portal e barra fixa de *Portal Preview*). A interface nunca usa índigo/violeta para outra coisa. A única exceção é a tag que alguém pintou assim (`EM-65`).

### 3.4 Tipografia (Self-Hosted) e Alinhamento
- **UI Principal:** **Inter** *self-hosted* (`.woff2` local sob CSP `font-src 'self'`), com recursos estilísticos para distinguir `1`, `I` e `l`, e *fallback* geométrico compatível em RTL (ex.: *IBM Plex Sans Arabic*).
- **Técnica / Códigos:** **JetBrains Mono** *self-hosted* (`.woff2`), exclusiva para códigos sequenciais (`PRJ-2026-0042`), chaves de API, webhooks e timestamps técnicos — sempre dentro de `dir="ltr"`.
- **Números Tabulares (`font-variant-numeric: tabular-nums`):** obrigatórios em tabelas, valores monetários, datas, contadores e timers.

| Papel | Tamanho / Altura | Peso | Uso |
| --- | --- | --- | --- |
| **Display / KPI** | `24px / 30px` | `600` | Números principais no `MetricsDashboard` |
| **Page Title** | `20px / 28px` | `600` | Título da tela no topo do Shell |
| **Section Title** | `15px / 22px` | `600` | Blocos, drawers e cabeçalhos de seção |
| **Menu Group** | `13px / 20px` | `600` | Nome de um grupo de links ao lado da página (`GROUP`), em `--text-primary` |
| **Body** | `14px / 20px` | `400 / 500` | Formulários, comentários, Portal do Cliente |
| **Dense UI / Table** | `13px / 18px` | `400 / 500` | `ResourceList`, sidebar, `KanbanBoard` |
| **Micro / Label** | `12px / 16px` | `500` | Cabeçalhos de coluna, metadados, chips |

### 3.5 Grade, Presets Curados e Movimento
Grade base de **`4px`**, com presets fechados em `core.tenants.branding`:
- **`radius_preset`:** `sharp` (`4/6px`), **`balanced` (padrão: `8/12/16px`)**, `soft` (`10/16/20px`).
- **`density_preset`:** `compact` (linhas `36px`), **`comfortable` (padrão Agency: `44px`)**, **`editorial` (padrão Portal/Guest: `52px`)**.
- **Elevação:** apenas `--shadow-sm` (dropdowns/popovers) e `--shadow-lg` (modais/*Command Palette*) no modo claro; cards estáticos não usam sombra.
- **Movimento:** transições curtas (`120ms–180ms`), respeitando `prefers-reduced-motion` e sem animações chamativas em estados de rotina.

---

## 4. Anatomia dos 3 Shells

Todos os Shells adotam posicionamento lógico (`inline-start` / `inline-end`), páginas de erro integradas (`403`, `404`, `419`, `500`) e a **Barra Inviolável de Portal Preview** (`36px` fixa no topo absoluto em `--status-portal`, exibindo alvo simulado, selo *Somente leitura* e botão *Sair*) sempre que `is_preview = true`.

| Dimensão | Agency Shell | Client Portal Shell | Guest View Shell (`/g/*`) |
| --- | --- | --- | --- |
| **Metáfora** | Oficina de precisão | Galeria de estúdio | Foco cirúrgico |
| **Navegação** | Sidebar recolhível (`240px` / `60px` em `--surface-canvas`) + Topbar (`52px`) | Barra superior horizontal (`64px`), grupos com até 1 nível abaixo (`EM-115`), sem sidebar | Nenhuma (cabeçalho mínimo `56px` + rodapé de validade `32px`) |
| **Largura útil** | Fluida (`100%` da folha `--surface-base`) | Centralizada (`max-width: 1120px`) | Adaptativa (`960px–1280px` p/ mídia) |
| **Densidade** | `comfortable` (ou `compact`) | `editorial` | `editorial` |
| **White-label** | Sutil (logo + acento contido) | Protagonista (marca da agência + seletor condicional de marca) | Protagonista |
| **Recursos exclusivos** | *Command Palette* (`⌘K`), menu da pessoa no pé da sidebar, *Drawers* laterais | Faixa serena de pendências (oculta se vazia), tela de confirmação multi-marca (`EM-03`) | Fluxo em 3 estados: Porta Neutra `GET` (anti-bot) → OTP opcional (`dir="ltr"`) → Palco do recurso |

---

## 5. Os 7 Arquétipos Oficiais e Componentes Críticos

### 5.1 Os 7 Arquétipos Declarativos (Nível 1)
1. **`ResourceList`:** zero linhas verticais, apenas *hairlines* horizontais (`1px`), ações reveladas no *hover*/foco, filtros salvos validados silenciosamente, paginação por cursor (*keyset*), contadores limitados (`99+`) e colunas numéricas alinhadas em `inline-end` com `tabular-nums`.
2. **`ResourceDetail`:** layout dividido (68% conteúdo + *Inspector* fixo `280px–320px` em `inline-end`), cabeçalho com código monoespaçado `dir="ltr"` e selo de portal, abas extensíveis alimentadas por `core.entity_links`. Campos internos não são renderizados no Portal ou em *Preview*.
3. **`ResourceForm` / `DrawerForm`:** drawers laterais (`480px–560px` em `inline-end`) com cabeçalho/rodapé fixos, validação inline abaixo do campo e campos `write-only` sem bolinhas falsas (exibindo data de configuração + ação *"Substituir"*).
4. **`KanbanBoard`:** colunas planas em `--surface-canvas`, cards `--surface-base` com máx. 3 níveis de informação (sombra apenas durante arraste), cartões em ordem de prazo, sem ordem manual, e conflito por campo com aviso e *"Mudar mesmo assim"* (`412`, `EM-60`). Uma coluna fora do filtro fica estreita e tracejada, e ainda recebe cartões. Quem arrasta pode desfazer, e tudo o que o mouse faz existe no teclado e em um menu. Em *Preview*, travamento real, sem otimismo.
5. **`CalendarTimeline`:** eventos em `--surface-subtle` com barra lateral de `3px` (`color_token`) evitando blocos arco-íris, linha fina de `1px` para "Hoje", início de semana por `locale` (`Intl`), espelhamento RTL e fallback automático para *Agenda* em mobile. No Gantt (`EM-60`), a cor da barra diz só se está em dia, atrasada ou terminada, e o status aparece pelo ícone. As subtarefas ficam abaixo da tarefa principal, que se dobra (`EM-61`).
6. **`MetricsDashboard`:** grade de 12 colunas com cards planos sem sombra (máx. 4 dados/card), **agrupamento obrigatório por moeda ISO 4217** (sem somar moedas distintas), gráficos planos de até 5 séries (eixo temporal sempre esquerda → direita mesmo em RTL).
7. **`ApprovalWorkspace`:** palco 70% / painel lateral 30% (`360px`), **Superfície Física (`dir="ltr"`)** travada para imagem, vídeo, PDF seguro sem JS e banners HTML5 em `iframe sandbox`, *filmstrip* inferior para revisão em lote e barra de decisão inequívoca (no máximo 2 ações).

### 5.2 Componentes Transversais Críticos
- **Status Silenciosos:** Nível 0 (texto neutro), Nível 1 (ponto `6px` + texto primário), Nível 2/3 (único caso com pílula em tinta suave).
- **Estado de uma conexão (`Status`, `EM-156`):** ponto de `8px` e o nome do estado ao lado, para serviços externos, API e webhooks. Verde: funciona, e alguém conferiu há pouco. Âmbar: funciona com um problema, ou ninguém conseguiu conferir. Vermelho: parou, e uma pessoa precisa agir. Cinza: desligado ou não conectado. A cor nunca aparece sem o texto.
- **Compositor de Comentários:** inicia sempre em **Nota Interna** (`--surface-subtle`). Ao alternar para **Visível ao Cliente**, a moldura assume `--status-portal`, exibe faixa de aviso e altera o botão para *"Publicar no portal"*. Menções `@usuario` usam tokens estruturados, alertando quando `show_assignees = false` mascara o nome para *"Equipe da Agência"*.
- **Notificações vs. Toasts vs. Banners:** Central do Sino (`380px`, abas *Pendências* e *Todas*, agrupamento inteligente, sem bolinha vermelha numérica); Toasts efêmeros (`4s`, máx. 2, apenas eco da ação do usuário); Banners inline para erros reais com `request_id` copiável.
- **Empty States & Error Boundaries:** estados vazios com ícone `24px`, 1 frase e 1 ação; *Error Boundaries* locais por slot/widget com `request_id` e botão *"Recarregar bloco"*.

---

## 6. Iconografia, Avatares, Paleta de Tags e Primitivos

### 6.1 Iconografia e Avatares
- **Biblioteca oficial:** **Lucide** (`stroke-width: 1.5`, licença ISC/MIT). Escala fixa: `14px` (inline), `16px` (UI padrão), `20px` (topbar), `24px` (estados vazios), herdando `currentColor`.
- **Marcas de canais (`EM-124`, `EM-126`):** Instagram, Google Ads e outras são a única exceção ao Lucide. Aparecem inteiras, nas cores oficiais de cada marca, e só ao lado do nome do canal que identificam. As cores são os tokens `--channel-*`, que nada mais pode usar. TikTok, Threads e X são pretos no tema claro e brancos no escuro.
- **Avatares:** círculo (`9999px`) para pessoas; quadrado arredondado (`6px–8px`) para empresas (`core.parties`). Fallback neutro em `--surface-subtle` + `--text-secondary`, só sem imagem: um logo não tem fundo nem borda por trás, e o transparente mostra a superfície onde está (pilhas limitadas a 3 + `+N`).

### 6.2 Tags e Paleta de Gráficos
**Tags têm cor livre**, em hexadecimal (`EM-65`). O primitivo `Tag` recebe a cor e calcula o resto: fundo com 14% dela e texto escurecido ou clareado até `4.5:1`, no tema claro e no escuro. **As etapas de um projeto também** (`EM-68`): fora do `Tag`, a cor delas aparece só como faixa, ponto ou barra, sem texto em cima. São as únicas cores de conteúdo fora dos tokens, junto com o texto do editor (`EM-58`).

**Gráficos usam uma paleta fechada** de oito tokens semânticos dessaturados (proibido hex livre; índigo/violeta reservado a `--status-portal`):

| Token | Claro (Fundo / Texto ref.) | Escuro (Fundo / Texto ref.) | Papel em Gráficos |
| --- | --- | --- | --- |
| `neutral` | `#F0F0F0` / `#404040` | `#2A2A2A` / `#D4D4D4` | Série *"Outros"* / baseline |
| `blue` | `#EEF4FB` / `#1D4E89` | `#18293D` / `#93C5FD` | 1ª série secundária |
| `teal` | `#EAF6F5` / `#115E59` | `#132E2D` / `#7DD3C8` | 2ª série secundária |
| `amber` | `#FAF3E6` / `#854D0E` | `#332712` / `#FCD34D` | 3ª série secundária |
| `orange` | `#FBF0EA` / `#9A3412` | `#351F15` / `#FDBA74` | 4ª série secundária |
| `rose` | `#FAEEF0` / `#9F1239` | `#351920` / `#FDA4AF` | 5ª série secundária |
| `green` | `#ECF6EF` / `#166534` | `#152D1E` / `#86EFAC` | Metas / séries positivas |
| `brown` | `#F4EFEA` / `#5C4033` | `#2E241E` / `#D6BBA6` | Categorias auxiliares |

### 6.3 Botões, Inputs Especiais, Loading e Confirmações
- **Botões (`sm: 28px`, `md: 34px`, `lg: 40px`):** `Primary` (máx. 1 por tela), `Secondary`, `Ghost` e `Danger` (sólido apenas no modal final). Estado *loading* preserva a largura original.
- **Inputs especiais:** moeda em `dir="ltr"` + `tabular-nums` + prefixo ISO 4217; `DATE` sem fuso vs. `TIMESTAMPTZ` com sigla de fuso + tooltip UTC; *Toggle* apenas para gravação imediata/políticas e *Checkbox* para formulários com *Salvar*.
- **Editor de texto (`EM-58`):** o texto que a pessoa escreve pode ter fonte, tamanho e cor livres. É a única exceção à paleta, vale só dentro da classe `.rich` e nunca para rótulos, botões ou números da tela. A cor passa por `--ink-readable`, que muda só a luminosidade para manter o contraste nos dois temas. As cores sugeridas são `--ink-1` a `--ink-9`.
- **Filtros e seleção (`EM-59`):** acima de uma lista só há a busca, à esquerda, e o botão **Filtros**, à direita. Cada filtro em uso vira uma etiqueta removível, inclusive o que já vem ligado. A barra de ações fica presa embaixo e só existe com algo selecionado. Toda ação em massa abre uma confirmação que diz quantos registros mudam, quantos ficam de fora e por quê. O que não dá para desfazer pede que a pessoa escreva a quantidade.
- **Carregamento:** *skeletons* planos em `--surface-subtle` para *Deferred Props* / *WhenVisible*; barra superior de `2px` em `--accent-solid` em transições Inertia acima de `150ms`.
- **4 Níveis de Confirmação:** (1) Reversível via toast *"Desfazer"*; (2) Simples com verbo explícito; (3) Destrutiva exigindo digitar o slug/nome exato; (4) **Modal de *Step-Up Auth*** (reautenticação ~10 min para domínios, admins, API keys, SSO e expurgo).

---

## 7. Acessibilidade, Teclado e Matriz RTL

- **Foco (`:focus-visible`):** `outline: 2px solid` com `outline-offset: 2px` em `--accent-solid` (ou `--text-primary` se contraste não-textual `< 3:1`). *Focus trap* em modais/drawers e alvos de toque `≥ 40px × 40px` em mobile e densidade `editorial`.
- **Atalhos globais (Agency Shell):** `⌘K` / `Ctrl+K` ou `/` (busca), `[` (recolhe ou abre a sidebar), `Esc` (fecha camada superior). Os de uma tecla só não valem enquanto a pessoa escreve. Ainda por fazer: `J`/`K` + `Enter` (navegação em lista) e `?` (ajuda de atalhos).
- **Matriz RTL:**
  - *Espelha automaticamente:* sidebar, topbar, drawers, alinhamentos lógicos (`start`/`end`), abas, setas de paginação e `KanbanBoard`.
  - *Permanece `dir="ltr"` (Superfície Física):* imagens, vídeos, canvas de pinos `(x, y)`, timers/barras de player, códigos sequenciais, valores monetários + ISO 4217, e-mails, URLs, API keys, payloads JSON, inputs de OTP e **eixo temporal de gráficos** no `MetricsDashboard`.

---

## 8. Contrato Público de Tokens (`Nível 2A / 2B`) e Portões de CI

### Fronteira Pública
- **Widgets Nível 2A (`/runtime/*.js`):** consomem apenas `--surface-*`, `--border-*`, `--text-*`, `--accent-*`, `--status-*`, `--tag-*`, `--radius-*`, `--space-*`, `--font-*`, `--shadow-*` e os módulos compartilhados `/runtime/react.js`, `/runtime/jsx-runtime.js` e `/runtime/ui-kit.js`. CSS próprio deve ser escopado (CSS Modules ou `[data-module="<slug>"]`).
- **Widgets Nível 2B (`iframe sandbox`):** recebem via `postMessage` tipado apenas `theme`, `dir`, `locale`, `is_preview`, `radius_preset`, `density_preset` e os valores resolvidos dos tokens semânticos.

### Os 5 Portões Automatizados no CI (ADR-04)
1. **Lint de Tokens e CSS:** bloqueia literais de cor (`#hex`, `rgb()`, `hsl()`, `oklch()`) fora do arquivo central de tokens, `!important` e seletores globais em módulos.
2. **Lint RTL:** bloqueia propriedades físicas (`ml-*`, `mr-*`, `left-*`, `right-*`, `text-left`, `border-l-*`) fora de blocos `/* rtl-physical-surface */`.
3. **Orçamento de Bundle e CSP (Nível 2A):** bloqueia React/`@core-mkt/ui-kit` duplicados no bundle, valida mapeamento `/runtime/*.js` sob `script-src 'self'`, emite **aviso em `50 KB` gzip** e **bloqueia em `150 KB` gzip** (exceção justificada apenas para editores/canvas pesados).
4. **Lint de i18n:** falha em strings visíveis fora de `t('<module>.<area>.<key>')` ou sintaxe ICU inválida.
5. **Auditoria de Acessibilidade (Playwright + `axe-core`):** valida os Arquétipos em `light/ltr`, `dark/ltr` e `light/rtl`, barrando violações `critical` ou `serious`.
