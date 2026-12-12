# Despesas

O proprietário cadastra, paga, edita e cancela despesas do estabelecimento, com categorias padrão e personalizadas e histórico de alterações.

Esta entrega inicia a fase 8 e entrega a seção 18 do escopo, exceto os efeitos das despesas nos totais. O painel financeiro do proprietário (seção 19) fica para a entrega seguinte e somará as despesas pagas pela data real de pagamento.

**Decisões confirmadas pelo usuário, a registrar em `docs/product.md` nesta entrega:**

- **D1:** uma despesa paga pode voltar para prevista, com justificativa.
- **D2:** o cancelamento é definitivo e exige justificativa. Para corrigir um cancelamento indevido, o proprietário cadastra a despesa novamente.
- **D3:** o proprietário cria, renomeia, desativa e reativa categorias personalizadas. Nenhuma é excluída, mesmo sem uso. Despesas antigas mostram o nome atual da categoria.
- **D4:** editar uma despesa, prevista ou paga, não exige nem solicita justificativa. O histórico continua registrando autor, instante e valores anteriores e novos. **Esta decisão substitui** a regra de `docs/product.md`, “Financeiro” (“Ao editar uma despesa, exija justificativa…”), e o item da seção 18 de `docs/implementation-scope.md` que exige justificativa em edição. Os dois textos mudam na subtarefa 6, junto do comportamento.

**Premissas apresentadas ao usuário e aceitas, a registrar em `docs/product.md` nesta entrega:**

- **P1:** uma despesa criada como prevista tem data prevista atual ou futura. Uma despesa criada como paga tem data de pagamento atual ou passada e data prevista livre, que a interface preenche com a data de pagamento.
- **P2:** a edição altera descrição, categoria, valor e data prevista e, em despesa paga, a data de pagamento. Em despesa prevista, uma data prevista nova não pode estar no passado, mas uma despesa atrasada pode conservar a data atual.
- **P3:** marcar como paga exige somente a data de pagamento, sem justificativa, e aparece no histórico.
- **P4:** desfazer o pagamento conserva a data prevista. A despesa pode voltar já atrasada.
- **P5:** o cancelamento vale para despesa prevista ou paga e preserva os valores e a data de pagamento.
- **P6:** o valor vai de R$ 0,01 a R$ 9.999.999,99. A descrição tem até 120 caracteres e o nome da categoria, até 60.
- **P7:** o nome da categoria é único no estabelecimento, sem diferenciar maiúsculas de minúsculas, considerando as categorias padrão e as inativas. Alterações de categoria não exigem justificativa.
- **P8:** ao editar, a despesa pode conservar uma categoria inativa, mas não trocar para uma.
- **P9:** a página `/painel/despesas` é desktop-first, exclusiva do proprietário e fica na navegação do painel. Com o acesso expirado, permanece disponível somente para leitura.
- **P10:** “Previstas” lista todas, da data prevista mais antiga para a mais recente, sem filtro de período. “Pagas” filtra pela data de pagamento, com o período padrão e o limite de 366 dias de “Meus atendimentos”, da mais recente para a mais antiga. “Canceladas” começa pelo cancelamento mais recente. As três são paginadas.
- **P11:** a página não mostra totais, que chegam com o painel financeiro.
- **P12:** a primeira despesa fixa o fuso do estabelecimento. Criar uma categoria não fixa.

### 1. Persistir despesas, categorias e histórico

- **O que:** criar as tabelas de categorias, despesas, alterações e tentativas de criação.
- **Motivação:** garantir no banco o isolamento, os estados válidos e a auditoria.
- **Onde:** nova migration em `backend/db/migrations/`; novo teste de migration em `backend/integration/`; `docs/architecture.md`, “Banco de dados”; `docs/operations.md`, “Migrations no deploy”.
- **Base documental:** D1 a D4, P6 e P7; `docs/product.md`, “Financeiro”; `docs/implementation-scope.md`, seções 3 e 18.
- **Requisitos de entrega:**
  - A migration cadastra de forma idempotente as nove categorias padrão, com código em inglês e nome em português, em tabela própria sem estabelecimento.
  - As categorias personalizadas pertencem a um estabelecimento e guardam nome, chave normalizada do nome e estado ativo. A chave é única por estabelecimento.
  - Cada despesa referencia exatamente uma categoria, padrão ou personalizada. A personalizada usa FK composta com o estabelecimento.
  - A despesa guarda descrição, valor inteiro em centavos, datas civis prevista e de pagamento, estado, versão, autor e instante da criação. O cancelamento guarda autor, instante e justificativa.
  - Constraints exigem data de pagamento em `paid`, recusam-na em `planned`, aceitam-na opcionalmente em `canceled` e exigem os três dados de cancelamento somente em `canceled`.
  - O histórico registra tipo, autor, instante, versões e valores anteriores e novos. Cada versão anterior origina no máximo uma alteração. A justificativa é obrigatória ao desfazer pagamento e cancelar, e ausente na edição e no pagamento.
  - As operações de criação guardam chave e HMAC, únicas por estabelecimento, como em `walk_in_creation_operations`.
  - Índices por estabelecimento atendem às três listas, e as FKs usam `ON DELETE RESTRICT`.
  - O `Down` é recusado enquanto houver despesas ou categorias personalizadas.
- **Verificação:** integração com PostgreSQL para cada constraint, referência cruzada entre estabelecimentos em categoria, despesa e histórico, seed das categorias e `Down` com e sem dados.

### 2. Administrar categorias pela API

- **O que:** entregar `GET /expense-categories`, `POST /expense-categories` e `PATCH /expense-categories/{category_id}`, que altera nome e estado ativo.
- **Motivação:** oferecer as categorias ao cadastro de despesas e permitir as personalizadas.
- **Onde:** `backend/openapi/openapi.yaml`; novo slice `backend/internal/expenses/`; nova `backend/db/query/expenses.sql`; `backend/internal/httpapi/handler.go`; `backend/cmd/api/main.go`; `csrfProtectedPaths` em `backend/internal/auth/middleware.go`; artefatos gerados; `docs/product.md`; `docs/architecture.md`, com nova seção “Despesas”.
- **Base documental:** D3, P6, P7 e P9; `docs/product.md`, “Financeiro”; `docs/architecture.md`, “Campos opcionais e atualizações parciais”.
- **Requisitos de entrega:**
  - Os três endpoints são exclusivos do proprietário. O profissional recebe `403`, e uma categoria de outro estabelecimento recebe `404`.
  - A leitura devolve categorias padrão e personalizadas, ativas e inativas, com o tipo de cada uma e `can_write`, e funciona com o acesso expirado.
  - As escritas exigem origem confiável, CSRF e direito de escrita. Categorias padrão não têm rota de alteração.
  - Nome repetido recebe conflito específico do campo, inclusive em criações simultâneas e em nomes acentuados com caixa diferente.
  - Repetir o mesmo nome ou estado confirma o resultado sem erro.
  - A criação de categoria não altera o marcador operacional.
- **Verificação:** testes unitários da normalização e dos limites. Integração para papéis, outro estabelecimento, acesso expirado, nome igual a categoria padrão, a uma inativa e a uma de outro estabelecimento, criações concorrentes, renomeação, desativação e reativação.
- **Dependências:** 1.

### 3. Cadastrar despesas pela API

- **O que:** entregar `POST /expenses`.
- **Motivação:** registrar despesas previstas ou já quitadas sem duplicar lançamentos.
- **Onde:** `backend/openapi/openapi.yaml`; `backend/internal/expenses/`; `backend/db/query/expenses.sql`; `backend/internal/httpapi/handler.go`; `backend/internal/auth/middleware.go`; artefatos gerados; `docs/product.md`; `docs/architecture.md`.
- **Base documental:** P1, P6, P8 e P12; `docs/product.md`, “Financeiro” e a regra de alteração do fuso; `docs/implementation-scope.md`, seções 2 e 7.
- **Requisitos de entrega:**
  - O corpo recebe `operation_key`, descrição, categoria, `amount_cents`, `planned_date`, `status` (`planned` ou `paid`), `paid_date` somente quando paga e `time_zone`.
  - As datas são civis e comparadas com o dia atual do estabelecimento, pelo horário do servidor avaliado depois dos bloqueios. Cada recusa identifica o campo.
  - Categoria inativa ou de outro estabelecimento é recusada sem revelar se existe.
  - A transação bloqueia o proprietário e depois o estabelecimento, na ordem da Agenda. Ela revalida credencial, fuso e direito de escrita e grava despesa, histórico inicial, operação e marcador operacional.
  - Repetir chave e dados devolve a despesa no estado atual, inclusive depois da meia-noite. A mesma chave com dados diferentes recebe `409 operation_conflict`.
  - Descrição e valores não aparecem em logs ou mensagens de erro.
- **Verificação:** testes unitários das datas por estado, inclusive a virada do dia nos fusos aceitos, e dos limites. Integração para os dois estados, papéis, outro estabelecimento, acesso expirado, categoria inativa, repetição, envios simultâneos, primeira despesa fixando o fuso e mudança de fuso concorrente.
- **Dependências:** 1 e 2.

### 4. Listar despesas pela API

- **O que:** entregar `GET /expenses` com `status`, `start_date`, `end_date`, `limit` e `offset`.
- **Motivação:** servir as três listas da página.
- **Onde:** `backend/openapi/openapi.yaml`; `backend/internal/expenses/`; `backend/internal/finance/period.go`; `backend/db/query/expenses.sql`; `backend/internal/httpapi/handler.go`; artefatos gerados; `docs/product.md`; `docs/architecture.md`.
- **Base documental:** P9 e P10; `docs/product.md`, “Financeiro”, regra de atraso.
- **Requisitos de entrega:**
  - A consulta é exclusiva do proprietário, limitada ao próprio estabelecimento, disponível com o acesso expirado e enviada com `Cache-Control: no-store`.
  - `status` é obrigatório. O período é aceito somente com `paid`.
  - O período reutiliza as regras de `internal/finance`: padrão, ordem, limite e mensagens. As funções necessárias passam a ser exportadas, sem mudar `GET /service-records`.
  - Cada item traz identificador, versão, descrição, categoria com nome atual e estado ativo, valor, datas, estado e, quando cancelada, o instante e a justificativa.
  - `overdue` é verdadeiro somente para `planned` com data prevista anterior ao dia atual no fuso do estabelecimento.
  - A resposta traz fuso, dia atual, `can_write`, período efetivo quando aplicável, `limit`, `offset` e `has_more`, lidos no mesmo snapshot `REPEATABLE READ`.
- **Verificação:** integração para ordem e paginação com empate de data, atraso na virada do dia, fronteiras do período, período recusado fora de `paid`, papéis, outro estabelecimento e acesso expirado. Conferir com `EXPLAIN` o uso dos índices. Os testes atuais de `GET /service-records` continuam passando.
- **Dependências:** 3.

### 5. Pagar e desfazer o pagamento pela API

- **O que:** entregar `POST /expenses/{expense_id}/payment` e `POST /expenses/{expense_id}/payment-reversal`.
- **Motivação:** controlar quando a despesa passa a compor, ou deixa de compor, os totais.
- **Onde:** `backend/openapi/openapi.yaml`; `backend/internal/expenses/`, com o fluxo transacional de alteração reutilizado pela subtarefa 6; `backend/db/query/expenses.sql`; `backend/internal/httpapi/handler.go`; `backend/internal/auth/middleware.go`; artefatos gerados; `docs/product.md`; `docs/architecture.md`.
- **Base documental:** D1, P3 e P4; `docs/product.md`, “Financeiro”.
- **Requisitos de entrega:**
  - O pagamento vale somente para `planned` e exige versão e data atual ou passada.
  - A reversão vale somente para `paid`, exige versão e justificativa, remove a data de pagamento e conserva a prevista.
  - Cada alteração avança a versão e grava a data de pagamento anterior e a nova no histórico, na mesma transação.
  - Repetir a solicitação com o mesmo autor e dados devolve o resultado enquanto ele for a versão vigente. Versão obsoleta ou estado incompatível recebe `409 expense_changed`.
  - As duas rotas são exclusivas do proprietário, com origem confiável, CSRF e direito de escrita. Uma despesa de outro estabelecimento recebe `404`.
- **Verificação:** integração para pagamento de despesa em dia e atrasada, data futura, reversão, novo pagamento, justificativa ausente, repetição, versão obsoleta, pagamento e reversão concorrentes, papéis, outro estabelecimento e acesso expirado.
- **Dependências:** 3.

### 6. Editar e cancelar pela API

- **O que:** entregar `PATCH /expenses/{expense_id}` e `POST /expenses/{expense_id}/cancellation`.
- **Motivação:** corrigir lançamentos sem perder os valores anteriores.
- **Onde:** mesmos arquivos da subtarefa 5; em `docs/product.md` e `docs/implementation-scope.md`, a substituição da regra de justificativa na edição.
- **Base documental:** D2, D4, P2, P5 e P8.
- **Requisitos de entrega:**
  - A edição recebe a versão e os campos alterados. Ela não recebe justificativa nem altera o estado, e `paid_date` só é aceita em despesa paga.
  - A edição grava no histórico autor, instante e valores anteriores e novos. Dados iguais não geram versão nem histórico.
  - Uma data prevista passada é aceita em despesa prevista somente quando não mudou. Uma categoria inativa é aceita somente quando já era a da despesa.
  - O cancelamento exige versão e justificativa e aceita `planned` ou `paid`. Uma despesa cancelada recusa qualquer alteração.
  - Autorização, concorrência e repetição seguem a subtarefa 5.
  - A documentação deixa de exigir justificativa na edição e mantém a exigência no cancelamento.
- **Verificação:** integração para edição de prevista, atrasada e paga, cada recusa de data e categoria, dados iguais, cancelamento nos dois estados, alteração após cancelamento, edição e pagamento concorrentes, repetição, papéis, outro estabelecimento, acesso expirado e reversão em caso de falha.
- **Dependências:** 5.

### 7. Consultar o histórico pela API

- **O que:** entregar `GET /expenses/{expense_id}/history`.
- **Motivação:** permitir que o proprietário confira quem alterou uma despesa e o que mudou.
- **Onde:** `backend/openapi/openapi.yaml`; `backend/internal/expenses/`; `backend/db/query/expenses.sql`; `backend/internal/httpapi/handler.go`; artefatos gerados; `docs/architecture.md`.
- **Base documental:** D1, D2 e D4; `docs/product.md`, “Financeiro”.
- **Requisitos de entrega:**
  - O histórico inclui criação, edição, pagamento, reversão e cancelamento, com autor, instante, valores anteriores e novos e justificativa quando houver.
  - A ordem é estável, da alteração mais recente para a mais antiga, com paginação.
  - A leitura é exclusiva do proprietário, usa `no-store` e funciona com o acesso expirado. Uma despesa de outro estabelecimento recebe `404`.
- **Verificação:** integração para uma despesa com todos os tipos de alteração, paginação, papéis, outro estabelecimento e acesso expirado.
- **Dependências:** 6.

### 8. Consultar despesas no painel

- **O que:** criar `/painel/despesas` com as listas “Previstas”, “Pagas” e “Canceladas”.
- **Motivação:** mostrar ao proprietário o que está por vencer, atrasado e pago.
- **Onde:** nova rota em `frontend/app/(session)/painel/despesas/`; `OwnerPanelShell`; novo workspace em `frontend/components/finance/`; `frontend/lib/finance/`; `frontend/app/design-system` para qualquer componente ou variante nova; `docs/product.md`, “Experiência de uso”; `docs/architecture.md`, “Frontend”.
- **Base documental:** P9 a P11; `docs/architecture.md`, “Estado”.
- **Requisitos de entrega:**
  - A página usa `SessionGuard` de proprietário, e a navegação do painel ganha “Despesas”.
  - “Previstas” abre por padrão e marca as atrasadas com texto, sem depender só de cor.
  - “Pagas” oferece o período e reutiliza a validação de `service-records.ts`, extraída para um módulo comum sem mudar “Meus atendimentos”.
  - Cada lista tem carregamento, vazio, erro com nova tentativa e paginação. Respostas obsoletas são descartadas, e uma página posterior vazia volta à anterior.
  - Valores aparecem em BRL e datas civis sem deslocamento pelo fuso do navegador.
- **Verificação:** Vitest para as três listas, atraso, período inválido, vazio, falha com nova tentativa, paginação, resposta obsoleta e modo somente leitura. Os testes de “Meus atendimentos” continuam passando.
- **Dependências:** 4.

### 9. Administrar categorias no painel

- **O que:** adicionar a modal “Categorias” à página de despesas.
- **Motivação:** permitir categorias próprias sem sair do fluxo de despesas.
- **Onde:** `frontend/components/finance/`; `frontend/lib/finance/`; `docs/product.md`, “Experiência de uso”; `docs/architecture.md`.
- **Base documental:** D3, P6 e P7; regra de `ModalActions` no `AGENTS.md`.
- **Requisitos de entrega:**
  - A modal mostra as categorias padrão sem ações e as personalizadas com “Renomear” e “Desativar” ou “Reativar”.
  - Nome repetido aparece no campo e preserva o texto digitado.
  - Uma mudança confirmada atualiza a lista de despesas e as opções do cadastro.
  - Em modo somente leitura, as ações ficam indisponíveis.
- **Verificação:** Vitest para criação, renomeação, desativação, reativação, nome repetido, falha com nova tentativa e modo somente leitura.
- **Dependências:** 2 e 8.

### 10. Cadastrar e editar no painel

- **O que:** adicionar “Nova despesa” e “Editar”, com formulário compartilhado.
- **Motivação:** lançar e corrigir despesas pela interface.
- **Onde:** mesmos diretórios da subtarefa 9; `parseMoneyCents` e `formatMoneyInput` em `frontend/lib/catalog/money.ts`; `useMutationRequest`.
- **Base documental:** D4, P1, P2, P6 e P8; `docs/architecture.md`, “Ciclo das mutações”.
- **Requisitos de entrega:**
  - O cadastro permite marcar “Já foi paga”, que pede a data de pagamento. A data prevista a acompanha até ser editada.
  - A edição começa com os valores atuais, não pede justificativa e mostra a data de pagamento somente em despesa paga.
  - As opções trazem somente categorias ativas e, na edição, a categoria inativa atual identificada como tal.
  - A chave da tentativa de criação muda com os dados. Depois de uma falha sem resultado conhecido, rascunho e chave sobrevivem ao fechamento da modal.
  - Depois do cadastro, a página mostra a lista do estado criado. Se a despesa paga estiver fora do período consultado, a confirmação informa a data.
  - Versão obsoleta orienta a atualizar a lista. `401`, `read_only` e `password_change_required` seguem o tratamento das demais mutações.
- **Verificação:** Vitest para criação prevista e paga, datas recusadas, acompanhamento da data prevista, edição sem campo de justificativa, categoria inativa, repetição com a mesma chave, versão obsoleta e `read_only`.
- **Dependências:** 3, 6, 8 e 9.

### 11. Pagar, desfazer, cancelar e ver o histórico no painel

- **O que:** adicionar “Marcar como paga”, “Desfazer pagamento”, “Cancelar despesa” e “Histórico”, e concluir a documentação.
- **Motivação:** completar o ciclo da despesa sem apoio técnico.
- **Onde:** mesmos diretórios da subtarefa 9; `docs/product.md`; `docs/architecture.md`; `docs/operations.md`, com nova seção de validação local; `docs/implementation-scope.md`.
- **Base documental:** D1, D2, P3 a P5 e P9.
- **Requisitos de entrega:**
  - As ações seguem o estado: prevista oferece pagar, editar e cancelar; paga oferece desfazer, editar e cancelar; cancelada oferece somente “Histórico”. Em modo somente leitura, resta “Histórico” em todas.
  - “Marcar como paga” começa com o dia atual do estabelecimento.
  - “Desfazer pagamento” e “Cancelar despesa” exigem justificativa. O cancelamento avisa que é definitivo.
  - O histórico mostra autor, instante, o que mudou e a justificativa quando houver.
  - Depois de cada ação, a lista é atualizada e o foco volta a um elemento existente.
- **Verificação:** Vitest para ações por estado, cada mutação, justificativa ausente, versão obsoleta, falha com nova tentativa, modo somente leitura e os cinco tipos de item do histórico.
- **Dependências:** 5, 6, 7, 8 e 10.

## Checklist a atualizar

- **Concluir na seção 18:** todos os itens, exceto os que tratam de totais (despesa prevista fora dos totais e exclusão das canceladas), que dependem do painel da seção 19. O item “Exigir justificativa e auditoria em edição ou cancelamento” passa a exigir auditoria nos dois casos e justificativa somente no cancelamento e ao desfazer o pagamento.
- **Concluir na seção 7:** integração do marcador operacional às despesas.
- **Avaliar nas seções 3, 6 e 23:** persistência de despesas e categorias, recusa de despesas ao profissional e histórico de auditoria. Marcar somente os itens inteiramente atendidos.
- **Manter pendente:** toda a parte do proprietário na seção 19 e o seed do plano e do preço na seção 3.

## Riscos

- **Totais retroativos:** sem justificativa na edição, mudar valor ou data de pagamento de uma despesa paga altera períodos já consultados sem registrar o motivo. O histórico conserva autor, instante e valores.
- **Lançamento em duplicidade:** a chave evita repetir a mesma tentativa, mas não dois cadastros intencionais da mesma conta. O cancelamento corrige o caso.
- **Filtros do painel financeiro:** despesas não têm profissional, serviço nem forma de pagamento. O efeito desses filtros sobre despesas e resultado líquido precisa ser decidido no planejamento da seção 19.

## Verificação conjunta

- Executar `make check` e `make build`.
- No navegador, como proprietário: criar uma categoria, cadastrar uma despesa prevista e outra paga, pagar, desfazer, editar e cancelar, conferindo lista, foco e “Histórico” a cada etapa. Repetir a consulta em tela estreita.
- Como profissional, conferir que a página e a API recusam o acesso.
- Conferir que código, OpenAPI, artefatos gerados, migration, documentos e checklist descrevem o mesmo comportamento.
