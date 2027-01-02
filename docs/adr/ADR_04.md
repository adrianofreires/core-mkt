# ADR-04: Arquitetura de UI, Design System Blindado, Slots de Extensão e i18n/RTL

- **Status:** Accepted (`v1.2`)
- **Date:** 2026-12-21
- **Scope:** Frontend (`React`, `TypeScript`, `Inertia`, `Vite`), `@erp/ui-kit`, i18n/l10n, RTL
- **Related ADRs:** ADR-01, ADR-02, ADR-03, ADR-05
- **Incorporated Amendments:** `EM-02`, `EM-03`, `EM-05`, `EM-08`, `EM-12`, `EM-13`, `EM-14`, `EM-16`, `EM-17`, `EM-18`, `EM-20`, `EM-36`, `EM-58`, `EM-59`, `EM-60`, `EM-61`, `EM-62`, `EM-63`, `EM-64`, `EM-65`, `EM-66`, `EM-68`, `EM-69`, `EM-70`, `EM-71`, `EM-72`, `EM-75`, `EM-76`, `EM-77`, `EM-78`, `EM-79`, `EM-81`, `EM-82`, `EM-83`, `EM-84`, `EM-85`, `EM-86`, `EM-87`, `EM-88`, `EM-89`, `EM-90`, `EM-91`, `EM-92`, `EM-94`, `EM-95`, `EM-96`, `EM-97`, `EM-98`, `EM-101`, `EM-99`, `EM-103`, `EM-104`, `EM-105`, `EM-106`, `EM-108`, `EM-109`, `EM-110`, `EM-111`, `EM-112`, `EM-113`, `EM-115`, `EM-116`, `EM-117`, `EM-118`, `EM-119`, `EM-120`, `EM-121`, `EM-122`, `EM-123`, `EM-124`, `EM-125`, `EM-126`, `EM-127`, `EM-128`, `EM-129`, `EM-130`, `EM-131`, `EM-133`, `EM-134`, `EM-135`, `EM-136`, `EM-137`, `EM-138`, `EM-139`, `EM-140`, `EM-141`, `EM-142`, `EM-143`, `EM-144`, `EM-145`, `EM-146`, `EM-147`, `EM-148`, `EM-149`, `EM-150`, `EM-151`, `EM-152`, `EM-156`, `EM-158`

## Context

O ERP precisa manter uma interface limpa, acessível, responsiva, white-label no Portal do Cliente (e em links convidados) e internacional (incluindo RTL) mesmo quando múltiplos módulos oficiais, híbridos da comunidade e apps externos coexistem no mesmo painel.

## Decisions

### 1. Três Shells Persistentes no Inertia (`EM-02`)
- **Agency Shell (Equipe Interna):** produtividade, sidebar agrupada por domínio, sino unificado de notificações (`EM-17`), *Command Palette* (`Cmd/Ctrl + K`) federada via `sdk.Search` (`EM-12`, `EM-75`), tema claro, escuro ou igual ao do aparelho, por pessoa (`EM-75`) e badges explícitas diferenciando *Interno* vs. *Visível ao Cliente*.
- **Client Portal Shell (Cliente Final):** clareza e baixa carga cognitiva, navegação enxuta (máx. 1 nível), seletor de marca (para grupos econômicos, com tela de confirmação explícita em links diretos multi-marca — `EM-03`) e **white-label completo** da agência, sem o nome nem a versão do sistema (`EM-89`).
- **Guest View Shell (`EM-02`):** variação minimalista derivada do Portal Shell para links convidados (`/g/*`) — cabeçalho white-label, sem menu lateral, sem seletor de marcas, exibindo apenas o arquétipo do recurso autorizado e rodapé discreto de validade/escopo.

Invariantes comuns: barra fixa inviolável de *Portal Preview* quando `is_preview = true`, páginas de erro (`403`, `404`, `419`, `500`) renderizadas dentro do Shell ativo e criptografia/limpeza de histórico do Inertia.

### 2. Modelo Híbrido de UI (Nível 1 + Nível 2 Controlado) (`EM-36`)
- **Nível 1 — Páginas Arquétipo Declarativas (padrão obrigatório, ~85% das telas):** o backend Go devolve via Inertia um schema estruturado e dados; o Shell React renderiza tudo usando os **7 Arquétipos Oficiais**:
  1. `ResourceList` — com **paginação por cursor (*keyset*)**, contagem limitada (`99+`) e validação silenciosa de filtros salvos (`EM-16`).
  2. `ResourceDetail` — com **abas e seções extensíveis** genéricas (`EM-14`) alimentadas por `core.entity_links`.
  3. `ResourceForm` / `DrawerForm` — integrado à validação e *flash toasts* do Inertia.
  4. `KanbanBoard` — com **contrato declarativo de mutação** (`allowed_transitions`, `can_reorder`, sem animação otimista enganosa no *Preview*), conflito conferido por campo, com resposta `412`, sem ordenação manual (`EM-60`), e suporte a drag/teclado em RTL (`EM-18`). O módulo o descreve em `Resource.Board`.
  5. `CalendarTimeline` — respeitando o primeiro dia da semana do `locale` via `Intl` (`EM-18`), com mês, semana, agenda no celular e Gantt (`EM-60`).
  6. `MetricsDashboard` — agrupando valores financeiros **sempre por moeda** por padrão (`EM-20`).
  7. `ApprovalWorkspace` — com **modo lote/coleção** (tira/grade para revisão de múltiplos itens com decisão individual e progresso do lote — `EM-08`). A revisão interna da equipe (`EM-88`) é a primeira a usá-lo, com versões, comparação e desenho sobre a imagem.
- **Nível 2A — Widgets Híbridos Nativos (`EM-36`):** módulos Go com interações ricas pré-compilam seus bundles ESM com Vite (modo biblioteca) e embutem `dist/` no pacote Go (`/vendor/<namespace>/`). Para preservar CSP estrito (`script-src 'self'`, sem `<script type="importmap">` inline), o compartilhamento de runtime segue o contrato:
  1. **Ponte do Host:** no bootstrap do Shell (antes de `createRoot().render(...)`), o host registra a instância única em `window.__ERP_HOST__` (`React`, `jsxRuntime`, `@erp/ui-kit`, contexto de i18n e helpers do Inertia).
  2. **Shims ESM em mesma origem:** o Core Go serve `/runtime/react.js`, `/runtime/jsx-runtime.js` e `/runtime/ui-kit.js` reexportando os símbolos de `window.__ERP_HOST__`.
  3. **Build do módulo:** o `vite.config.ts` do widget externaliza `react`, `react/jsx-runtime` e `@erp/ui-kit` e os reescreve via `rollupOptions.output.paths` para `/runtime/*.js`.
  4. **Build do Shell:** o `vite.config.ts` do Core declara `build.rollupOptions.external: [/^\/vendor\//]` para não tentar resolver em build os assets embutidos via `//go:embed`.
- **Nível 2B — Widgets de Apps Externos:** serviços não auditados rodam em `iframe` com `sandbox` restrito, recebendo tokens CSS, tema, idioma e `dir` via `postMessage` tipado, sem acesso ao DOM ou cookies do ERP.

### 3. Mapa Fechado de *Extension Slots*
- **Agency Shell:** `agency.sidebar.group`, `agency.topbar.quick_actions`, `agency.command_palette.commands`, `agency.dashboard.widgets`, `agency.party.tabs`, `agency.party.summary`, `agency.resource_detail.tabs` (`EM-14`), `agency.settings.module`.
- **Client Portal Shell:** `portal.nav.items`, `portal.dashboard.widgets`, `portal.dashboard.pending_actions`, `portal.account.tabs`, `portal.resource_detail.tabs` (`EM-14`).

### 4. Design Tokens, Menções e White-Label Seguro
- **Três camadas de tokens:** Primitivos (privados), **Semânticos** (contrato público obrigatório: `--surface-*`, `--border-subtle`, `--text-*`, `--accent-*`, `--status-*`) e de Componente (internos do `@erp/ui-kit`).
- **Menções estruturadas (`EM-12`):** comentários e notas gravam `@usuario` como token estruturado (referência ao `membership`), resolvido na renderização para o nome real (agência) ou rótulo neutro como *"Equipe da Agência"* (portal com `show_assignees = false`).
  - **Em uso (`EM-64`):** o texto guarda `<span data-mention="<vínculo>">`, ou `all` para "Todos", e o servidor escreve o nome atual cada vez que mostra. `sdk.RichTalk` aceita menções; `sdk.Rich`, dos outros textos, as troca pelo nome.
- **White-label curado:** agências configuram logo claro/escuro, favicon, cor primária, preset de arredondamento/densidade e estilo de neutro em `core.tenants.branding` (sem CSS livre), com cálculo automático de contraste mínimo **WCAG AA**.
  - **Em uso (`EM-65`):** um símbolo e a cor primária, no *Agency Shell* e na tela de entrada. As outras opções esperam uma necessidade real.
- **Faixa de anúncio (`EM-95`):** a agência e o portal mostram no alto da página um só anúncio em destaque, com quantos mais esperam. É neutra, sem cor de alerta, some quando a pessoa o lê, e não aparece na página que já o mostra.
- **Botões do topo (`EM-97`):** ao lado do sininho ficam o "+", que cria, e o cronômetro. Enquanto o cronômetro conta, ele fica largo e passa para antes do "+", e volta ao parar. Por meio segundo depois da troca o "+" ignora o clique, para um clique duplo não abrir o menu. No celular, o cronômetro que conta tem uma linha só dele.
- **Notificações no navegador (`EM-98`):** ficam no começo de "O que avisar" e em "Minha conta" no portal. O navegador só pergunta depois do clique da pessoa, nunca ao abrir uma página, e o convite no sino aparece até alguém ligar ou fechar, uma vez só. O código que roda com o sistema fechado é `/push.js`, sem dados de ninguém.
- **Cancelar (`EM-99`):** fica no menu da tarefa, ao lado de excluir, e sem a cor de perigo, porque dá para reabrir. No Kanban, a coluna "Cancelada" só aparece quando o filtro pede, e não recebe cartão. O prazo original fica embaixo do prazo, em texto neutro, e nos dados da tarefa com a diferença em dias, só quando o prazo mudou.
- **Zero FOUC:** a *Root View* (`app.html`) injeta `lang`, `dir`, tema e variáveis CSS de white-label no servidor antes da hidratação do React.

### 5. Resiliência, Performance e Tempo Real
- **Error Boundaries:** todo slot, aba e widget é isolado para exibir erro local discreto com `request_id` (e ação de recuperação local) sem derrubar o painel.
- **Carregamento Progressivo:** *Deferred Props* e *WhenVisible* do Inertia com *skeletons* oficiais.
- **Separação de canais Broadcast / Live Props (`EM-05`):** canais são estritamente separados por escopo (**`agency`**, **`portal`** e **`guest`**), impedindo que atividade interna (comentário interno, rascunho de versão) gere reload ou vazamento lateral no navegador do cliente.

### 6. Internacionalização (i18n), Localização (l10n) e RTL
- **Idioma-fonte:** inglês (`en`) obrigatório com namespace `<module>.<area>.<key>` e **ICU MessageFormat**.
- **Cascata de idioma:** preferência do usuário → idioma da conta cliente → idioma da agência → `Accept-Language` → `en`.
- **Cache versionado:** o `Share` do Inertia envia apenas idioma ativo, `dir`, locale regional e `i18n_version`; os dicionários são cacheados em endpoint versionado sob demanda.
- **Aba Assinatura (`EM-108`):** os componentes de `resources/js/records/signing/` servem para qualquer registro com `sdk.Signing`. A página sempre diz que a equipe informou as assinaturas e que o sistema não as conferiu. Um registro anulado fica riscado, com o motivo. Quem não vê os valores lê só os nomes e quem já assinou.
- **Todo campo de valor (`EM-109`):** a moeda vem antes do número, nos componentes de `resources/js/money/`. A pergunta só existe para a agência com mais de uma moeda, começa na principal e nunca esconde a moeda que o valor já tem. Trocar a moeda não converte o número. Um total com duas moedas é uma linha para cada uma, com a frase "Um total para cada moeda, sem conversão."
- **Buscar um índice (`EM-110`):** `IndexField` é um cartão com um botão no formulário. Nada sai antes de alguém tocar nele, os campos que ele preenche continuam editáveis, e um mês que falta aparece pelo nome, com a saída ao lado.
- **Assinar por um link (`EM-111`):** cada pessoa tem um cartão com o que aconteceu desde o envio, e a prova da assinatura abre em uma gaveta que diz o que ela não prova. A página de quem assina usa o Guest View Shell, com o texto no papel e uma barra fixa com um botão principal. "Para você assinar" só aparece no menu de quem tem algo para assinar.
- **A página do contrato (`EM-112`):** o texto e a assinatura ficam na mesma aba, com os dados de cada pessoa que assinou à vista, sem gaveta. As versões antigas vão para o histórico. O fim do contrato é uma data que a pessoa escolhe.
- **O contrato no portal (`EM-113`):** o que espera a assinatura da pessoa vem antes de tudo na primeira página. Quem não assina lê o texto e o nome de quem falta, sem botão. Assinar, conversar e recusar são três caminhos separados, cada um na sua gaveta, e a conversa da equipe fica na aba Comentários, junto da interna e nunca misturada com ela.
- **O menu do portal (`EM-115`):** Início e o que espera uma resposta ficam sempre à vista, com o número do que espera. O resto fica em Trabalho, Financeiro e Empresa, e um grupo com uma página só vira o link dela. Em telas com menos de 1024 px, um botão Menu abre todas as páginas de uma vez, sem nada para expandir.
- **A página de arquivos do portal (`EM-116`):** reúne os arquivos das tarefas, das aprovações e da marca que o contato já alcança, com busca, filtros e o link de onde cada um está. Não há uma permissão para ela: cada contato vê só os das áreas que já tem. No celular, os filtros ficam atrás de um botão.
- **Os dados da empresa no portal (`EM-117`):** a página mostra cada dado e, ao lado, o que o cliente pediu. O formulário envia só o que mudou. Para a equipe, o pedido é um cartão no topo da página do cliente, e cada dado tem duas opções: o que o cliente pediu ou como está hoje. Nenhuma vem marcada.
- **Canais do cliente (`EM-147`):** uma aba do Cadastro, abaixo de Marca. Cada linha tem o ícone, o nome, o endereço, que abre o perfil, e a observação. Só o que o cliente vê tem uma marca. O formulário aceita `@perfil` nas redes em que isso basta e diz o que falta quando o endereço não serve.
- **A página da fatura (`EM-148`):** usa o Guest View Shell. Primeiro vem quanto pagar hoje, depois como pagar e quem recebe, e só então a conta. Quem é da equipe a vê com a barra de visualização, no idioma do cliente. Na fatura, o cartão "A página do cliente" diz para quem foi, se o e-mail saiu e quando a página foi aberta.
- **Formas de pagamento (`EM-158`):** cada forma é uma caixa marcada, e o serviço é um campo pequeno ao lado, que só existe quando há mais de um. Os avisos sobre a conta ficam abaixo do próprio campo.
- **Pagar na página da fatura (`EM-149`):** as formas de pagar são botões lado a lado, e nada é cobrado antes de o cliente escolher uma. O Pix tem o código para a câmera e para copiar, e o boleto, o número e o PDF. A página pergunta sozinha se o dinheiro chegou. Se o serviço não responde, aparecem os dados da conta da agência.
- **Cartão e devolução na tela (`EM-150`):** o cartão abre a página segura de quem cobra, em outra aba, e a da fatura muda sozinha depois do pagamento. Na fatura, a equipe lê cada pagamento que veio pela internet, com a tarifa, o dia em que o dinheiro entra e o que já voltou. O formulário da devolução diz, antes do botão, que o dinheiro sai de verdade e o que acontece em cada forma de pagar.
- **Cartão dentro da página (`EM-151`):** os campos do cartão são um quadro do Stripe dentro da página da fatura, com as cores e a fonte dela. Um cartão recusado diz por que no mesmo lugar, e a pessoa tenta de novo sem sair. Se os campos não carregam, a página diz isso. Um serviço só aparece nas formas e nas moedas em que funciona.
- **Fatura recorrente (`EM-152`):** a fatura pergunta se ela se repete, no mesmo lugar e com as mesmas palavras de um gasto. A página dela diz quando vence a próxima, e cancelar a última pergunta o que acontece com as próximas. O envio automático fica em Configurações, "Faturas", desligado, com a explicação ao lado do botão. Ele nasceu em "Meios de pagamento" e saiu de lá, porque não depende de nenhum serviço conectado. Sem portal ou sem e-mail no servidor, a página diz por que não há botão. Uma fatura também passa a ter lembretes.
- **O Resumo do Financeiro (`EM-119`):** as frases vêm antes dos números, e só o que está atrasado fica em vermelho. Cada linha do lucro tem a sua explicação ao lado, sem glossário, e o link dos lançamentos que a formam. O sinal de menos é lido por leitores de tela. A escolha do mês e do jeito de contar fica no endereço, e o que é o normal fica fora dele. Sem nenhuma conta, a página só diz por onde começar.
- **Faturas (`EM-127`):** a página de uma fatura mostra a conta inteira, do total ao que ainda deve chegar. Quando chega menos dinheiro, a pergunta é o que houve com o resto, sem nomes de contabilidade, e a resposta diz o que muda antes de alguém confirmar. No formulário, o que a maioria não usa fica em "Só se precisar".
- **Faturas no extrato (`EM-128`):** quando o valor fecha, a linha já vem com a fatura e o motivo. Quando não fecha, ela não sugere nada, diz por quê e oferece o que pode ter acontecido, com o valor da diferença em cada opção.
- **Devoluções e atrasos (`EM-129`):** antes de registrar uma devolução, a pessoa lê até quanto pode devolver e quanto o lucro diminui. Quando a fatura também tem dinheiro do cliente, o sistema pergunta qual dos dois voltou. O resumo lista os clientes com faturas atrasadas só quando há mais de um, porque a frase do topo já diz quem é o único.
- **Textos para copiar (`EM-130`):** o texto começa fechado e diz que o sistema não envia nada. Quando o navegador não deixa copiar, a página seleciona o texto e avisa.
- **Conferir o que o sistema preparou (`EM-131`):** cada item já vem marcado, menos o que ainda precisa de uma resposta, cujos campos aparecem abertos. O total acompanha o que a pessoa escreve, o botão diz quantos vai criar, e o que alguém deixa de fora continua na página, com o caminho de volta. Na lista há só uma linha, e apenas enquanto há o que conferir.
- **Ligar a criação automática (`EM-133`):** fica em Configurações, "Faturas", junto do envio automático e no grupo do Financeiro, com "Meios de pagamento" e as categorias, porque vale para a agência inteira e se escolhe uma vez. Antes ficava na página em que se conferem as faturas do mês, que agora só diz se está ligada e leva até a escolha. Cada escolha continua com a sua permissão: quem só pode fazer uma não vê a outra. O texto diz o que continua esperando por uma pessoa.
- **A ação na própria linha (`EM-134`):** uma lista em que quase toda linha espera a mesma ação mostra o botão dela em cada uma, com borda e sem cor, e a pergunta abre ao lado, com o nome e o valor do registro. Os totais ficam acima das abas e não mudam com a busca nem com a aba, e só o que está atrasado usa a cor de perigo, no texto menor.
- **Perguntar só quando há o que explicar (`EM-135`):** o pagamento começa com o valor inteiro já escrito, e a pergunta sobre a diferença aparece só quando alguém muda esse valor.
- **Uma pergunta em vez de duas (`EM-136`):** “Como a agência paga?” junta as parcelas e a repetição, porque um gasto nunca é as duas coisas.
- **Uma página que só aparece quando há algo nela (`EM-137`):** a aba Dinheiro dos clientes não existe para a agência que nunca pagou nada por um cliente. Em um celular, uma tabela esconde as colunas marcadas como `Wide`, e o número principal da linha é o da última que sobra.
- **O botão leva o que já se sabe (`EM-138`):** Cobrar do cliente abre a fatura com o cliente, a conta e o valor que falta, e a pessoa só confere e diz o vencimento.
- **A soma na frente da pessoa (`EM-139`):** quem escolhe várias faturas ou despesas para um movimento vê a soma ao lado do valor do banco. Só quando elas diferem aparece uma pergunta, com os motivos que explicam aquela diferença, e o botão só funciona quando tudo fecha.
- **Até quando um número foi conferido (`EM-140`):** a lista de contas diz até que dia cada saldo foi igual ao do banco, em palavras e sem cor. Só a página da conta avisa de uma diferença, com o valor e o dia.
- **Explicar uma diferença (`EM-141`):** a conta mostra a soma linha por linha, uma frase que diz onde procurar primeiro, e só depois as listas, cada uma com os botões ao lado do que eles mudam. A frase vem só dos números, e nunca afirma o que aconteceu.
- **Dois modos de ler os mesmos números (`EM-142`):** o modo Simples começa com frases e abre em palavras do dia a dia; o modo Contábil tem a forma que o contador espera, com contas numeradas e porcentagens. Os dois nunca mostram números diferentes. Uma tabela larga rola dentro dela mesma, com o nome da linha sempre à vista, e diz a moeda uma vez só.
- **Clientes em palavras e em classes (`EM-143`):** no modo Simples, os grupos da curva ABC têm nomes que dizem o que são, e a letra do contador fica na explicação. O risco vem primeiro, como frase. Cada cliente abre ao lado da página a conta da sobra e como ficaria a agência sem ele, com o que essa conta supõe.
- **O futuro em meses (`EM-144`):** a previsão diz primeiro se vai faltar dinheiro, em que dia e quanto. Cada mês mostra o dia mais apertado, e abre os dias com o saldo depois de cada um. O que é estimativa, o que está atrasado e o que depende de um contrato que termina tem essa palavra ao lado do nome.
- **O que olhar antes (`EM-145`):** uma página pode listar pontos para ver antes de um passo maior. Cada um diz por que importa e tem o botão que resolve. Nenhum impede, e o que já está certo também aparece.
- **Arquivo de números (`EM-146`):** na planilha, cada número, cada porcentagem e cada observação tem a sua coluna, para somar e filtrar. No papel, deitado, uma tabela larga continua em outra, com os nomes das linhas de novo.
- **Formatação regional:** `Intl` nativo no cliente para moedas (`BIGINT` + ISO 4217), datas UTC (`TIMESTAMPTZ`), datas civis (`DATE`) e início de semana.
- **RTL estrutural e Superfície Física (`EM-08`):** propriedades lógicas CSS/Tailwind (`start`/`end`) em toda a interface, com exceção oficial de **Superfície Física (`dir="ltr"` isolado)** para mídia (imagem/vídeo), canvas de coordenadas `(x, y)`, timers de player, códigos amigáveis (`PRJ-2026-0014`) e valores monetários.

### 7. Travas Automatizadas no CI
1. Lint de tokens semânticos (bloqueio de hex/RGB literais, `!important` e CSS global).
2. Lint de propriedades lógicas CSS/Tailwind (RTL).
3. Integridade de traduções (ICU válido, cobertura de `en`, zero strings soltas).
4. Orçamento de bundle e conformidade CSP (`script-src 'self'`) para widgets Nível 2A (bloqueando React duplicado e exigindo imports via `/runtime/*.js`, `EM-36`).
5. Auditoria automatizada de acessibilidade (claro, escuro e RTL).
6. Validação JSON Schema dos payloads de Páginas Arquétipo emitidos pelo backend Go.