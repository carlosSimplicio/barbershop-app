# Painel financeiro do proprietário

Concluir a fase 8 do MVP com uma visão do regime de caixa do estabelecimento, com indicadores e tabelas paginadas que usem o mesmo período e os mesmos critérios.

## Decisões confirmadas

- Despesas pagas e resultado líquido aparecem somente na visão geral do período. Ao aplicar profissional, serviço ou forma de pagamento, o painel mostra os indicadores e a tabela dos atendimentos correspondentes.
- A tabela de atendimentos inclui somente registros financeiros válidos, inclusive gratuitos. A tabela de despesas inclui somente as pagas. A Agenda e Despesas continuam sendo os pontos de consulta do histórico.
- O período segue as consultas financeiras existentes. A API usa do primeiro dia do mês até hoje por padrão e aceita intervalos de até 366 dias civis, com datas inicial e final inclusivas no fuso do estabelecimento.

### 1. Consultar indicadores e lançamentos pela API do proprietário

- **O que** — Entregar `GET /api/v1/financial-dashboard` com os indicadores e as páginas de registros que os compõem. Ler fuso, totais e páginas em uma transação `REPEATABLE READ` somente leitura.
- **Motivação** — Garantir que uma correção, anulação ou mudança no estado de uma despesa concorrente com a consulta produza um resultado internamente consistente.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/finance`, `backend/db/query/financial_records.sql`, `backend/db/query/expenses.sql`, `backend/internal/httpapi/handler.go`, `backend/cmd/api/main.go` e `backend/integration`. Usar os índices de `00035_service_records_recognition_indexes.sql` e `00036_expenses.sql` e regenerar OpenAPI e `sqlc` com `make generate`.
- **Base documental** — `docs/product.md`, “Financeiro” e “Indicadores financeiros”; `docs/architecture.md`, “Visão financeira” e “Despesas”; `docs/implementation-scope.md`, seções 18 e 19. Registrar as decisões confirmadas em `docs/product.md` e o contrato entregue em `docs/architecture.md`.
- **Requisitos de entrega**
  - A consulta exige sessão de proprietário apta, deriva o estabelecimento do `Principal`, continua disponível com o acesso expirado e retorna `Cache-Control: no-store`. Recusa sessão ausente e papel de profissional.
  - `start_date` e `end_date` reutilizam a validação e o padrão de período de `internal/finance`. A resposta informa o período efetivo e o fuso utilizados.
  - `professional_id`, `service_id` e `payment_method` são opcionais e combinados por interseção. Os dois IDs são UUIDs e as formas válidas são `pix`, `card` e `cash`. Recusar parâmetros de filtro vazios, repetidos ou malformados com erro por campo. IDs inexistentes ou de outro estabelecimento produzem lista vazia e indicadores de atendimento zerados, sem distinguir os casos.
  - Faturamento, comissões e contagem usam os registros com `voided_at IS NULL` após os filtros. Reservas entram pela data civil da conclusão e avulsos pela ocorrência, ambas registradas em `service_records.completed_at`. Correções de valor preservam essa data. Usar os valores registrados no atendimento e contar gratuitos nas consultas sem filtro de forma de pagamento.
  - O ticket médio usa a regra já existente de metade para cima, em centavos inteiros, e vale zero quando a contagem é zero. Os indicadores cobrem o período inteiro, independentemente da paginação.
  - A visão geral inclui a soma das despesas com `status = 'paid'` e `paid_date` no intervalo inclusivo. Resultado líquido é faturamento menos comissões e despesas, inclusive quando negativo. Com algum filtro de atendimento, a resposta omite o grupo de despesas, sua página e o resultado líquido. Zero representa valor apurado.
  - Atendimentos usam `limit` e `offset`. Despesas usam `expense_limit` e `expense_offset`. Aplicar os padrões de `internal/platform/pagination` e devolver `limit`, `offset` e `has_more` por página disponível. Ordenar pela data de reconhecimento ou de pagamento, da mais recente para a mais antiga, com desempate por ID. As consultas usam o mesmo recorte das respectivas somas, aproveitam os índices existentes e projetam somente os campos necessários às tabelas.
  - Preservar o contrato de `GET /service-records`, inclusive a listagem de anulados e o escopo da visão do profissional, e o contrato de `GET /expenses`. Compartilhar as regras existentes de período e ticket médio. Reaproveitar a consulta de despesas pagas ou sua projeção quando o contrato permitir, mantendo os critérios de pagamento e data consistentes.
- **Verificação** — Testes unitários para período, interseção e erros de filtros, ticket médio e resultado líquido negativo. Integração HTTP em PostgreSQL real com reservas e avulsos, gratuitos e anulados, profissionais e serviços inativos, filtros combinados, IDs estrangeiros e inexistentes, dois tenants, sessão de profissional e acesso expirado. Cobrir virada do dia local, correções de recebimento, contagem e totais em páginas distintas, despesa prevista, paga, cancelada e com pagamento desfeito. Verificar coerência entre soma e linhas sob mudança concorrente e preservar as suítes `service_records_test.go` e `expenses_list_test.go`.

### 2. Incorporar uma tabela responsiva ao design system

- **O que** — Criar a apresentação compartilhada de uma tabela de leitura para os lançamentos, com exemplo na referência React do design system.
- **Motivação** — Dar a atendimentos e despesas uma apresentação consistente e permitir comparar valores por coluna em telas largas.
- **Onde** — `frontend/components/ui`, `frontend/app/design-system/showcase.tsx` e `docs/architecture.md`.
- **Base documental** — `AGENTS.md`, regras do design system; `docs/implementation-scope.md`, fase 8 e seção 4; `docs/product.md`, “Experiência de uso”.
- **Requisitos de entrega**
  - A tabela usa marcação semântica, nome acessível e cabeçalhos associados às colunas. Valores monetários têm alinhamento consistente e usam os tokens existentes.
  - Em telas estreitas, todas as colunas permanecem acessíveis e eventual rolagem horizontal fica restrita à região da tabela, com acesso por teclado e foco visível.
  - A referência do design system demonstra o mesmo componente usado pelas duas tabelas. O componente recebe conteúdo da aplicação e mantém consultas, paginação e regras financeiras no workspace.
- **Verificação** — Vitest para nome acessível, cabeçalhos e região rolável quando aplicável. Conferência manual do exemplo com teclado, em telas larga e estreita.

### 3. Abrir o painel e consultar indicadores por período

- **O que** — Adicionar “Financeiro” em `/painel/financeiro`, utilizando a navegação do proprietário e o cliente tipado da API. Entregar a leitura dos indicadores e a aplicação do período.
- **Motivação** — Permitir que o proprietário acompanhe faturamento, comissões, despesas pagas, resultado líquido, atendimentos e ticket médio em um mesmo recorte.
- **Onde** — `frontend/app/(session)/painel/`, `frontend/components/session/owner-panel-shell`, `frontend/components/finance`, `frontend/lib/finance`, `PeriodFilter`, `ConsultedPeriod` e `MetricGroup`.
- **Base documental** — `docs/product.md`, “Indicadores financeiros” e “Experiência de uso”; `docs/architecture.md`, “Visão financeira”, contrato de sessão e coordenação de requisições.
- **Requisitos de entrega**
  - `SessionGuard` protege a rota para o proprietário. A navegação indica a página atual e a consulta funciona com o acesso expirado.
  - A primeira consulta usa o padrão da API. O painel identifica o período efetivo retornado e formata os valores em BRL e as datas em `pt-BR`.
  - “Consultar” aplica o período válido do formulário. A validação por campo impede consultas com um intervalo inválido. Atualizar, paginar e tentar novamente usam o último recorte aplicado.
  - A interface cancela consultas obsoletas e impede respostas antigas de aparecerem como atuais. Carregamento, erro com nova tentativa e período sem lançamentos são distinguíveis. Uma resposta inválida segue o estado de erro. `401` retira o conteúdo protegido, em conformidade com a guarda e o cliente HTTP.
- **Verificação** — Vitest para papel e rota, período padrão e aplicado, rascunho inválido, resultados zerados e negativos, erro e nova tentativa, `401` e resposta obsoleta.
- **Dependências** — 1.

### 4. Detalhar os atendimentos que compõem os indicadores

- **O que** — Exibir a página de atendimentos válidos na tabela financeira e ligar seus controles de paginação à consulta do painel.
- **Motivação** — Permitir conferir os lançamentos que compõem faturamento, comissões, contagem e ticket médio.
- **Onde** — Workspace financeiro do proprietário, `frontend/lib/finance` e tabela do design system.
- **Base documental** — `docs/product.md`, “Financeiro” e “Indicadores financeiros”; decisão confirmada sobre os lançamentos nas tabelas.
- **Requisitos de entrega**
  - Cada linha identifica data de reconhecimento no fuso retornado, profissional, serviço, forma de pagamento, valor cobrado e comissão. Atendimentos gratuitos mostram valor zero e ausência de forma de pagamento. A API e a tabela expõem somente os dados necessários à conferência financeira.
  - A tabela preserva a ordenação da API e apresenta um estado vazio para o recorte consultado. Paginar mantém o período aplicado e os totais do período inteiro, com controle independente da tabela de despesas quando ela estiver disponível.
- **Verificação** — Vitest para os valores exibidos em um atendimento gratuito e um pago, data no fuso retornado, paginação, preservação do período e estado vazio.
- **Dependências** — 1, 2 e 3.

### 5. Detalhar as despesas pagas que compõem o total

- **O que** — Exibir a tabela de despesas pagas da visão geral e ligar seus controles de paginação à consulta do painel.
- **Motivação** — Permitir conferir os pagamentos que compõem o indicador de despesas e o resultado líquido.
- **Onde** — Workspace financeiro do proprietário, `frontend/lib/finance` e tabela do design system.
- **Base documental** — `docs/product.md`, “Financeiro” e “Indicadores financeiros”; `docs/implementation-scope.md`, seção 18.
- **Requisitos de entrega**
  - Cada linha identifica descrição, categoria, data real de pagamento e valor. A data civil de pagamento aparece no mesmo dia retornado pela API.
  - A tabela preserva a ordenação da API e apresenta um estado vazio para o período sem despesas pagas. Paginar preserva o período, a posição dos atendimentos e o total de despesas do período inteiro.
  - Depois de verificar a composição dos totais, marcar na seção 18 os itens sobre exclusão de despesas previstas e canceladas.
- **Verificação** — Vitest para campos e data civil, total com mais de uma página, paginação independente e período sem despesas.
- **Dependências** — 1, 2 e 3.

### 6. Combinar filtros de atendimento no painel

- **O que** — Incluir seletores de profissional, serviço e forma de pagamento junto ao período. Identificar o recorte aplicado e vincular ao mesmo resultado os indicadores e as tabelas.
- **Motivação** — Permitir investigar atendimentos por critérios combinados sem atribuir as despesas do estabelecimento a um subconjunto da operação.
- **Onde** — Workspace financeiro do proprietário, `frontend/components/finance/period-filter`, `SelectField`, `frontend/lib/professionals/professionals-api.ts` e `frontend/lib/catalog/catalog-api.ts`.
- **Base documental** — `docs/product.md`, “Indicadores financeiros”; `docs/architecture.md`, coordenação de requisições; `docs/implementation-scope.md`, seção 19; decisão confirmada sobre despesas e resultado líquido.
- **Requisitos de entrega**
  - Profissionais e serviços do próprio estabelecimento são selecionáveis, inclusive inativos com histórico. Reutilizar as leituras paginadas do painel e permitir alcançar opções além da primeira página. As formas de pagamento usam os rótulos de Pix, cartão e dinheiro já adotados.
  - “Consultar” aplica as seleções e o período juntos e volta à primeira página. Atualizar, tentar novamente e paginar preservam a consulta aplicada. Alterar seleções sem consultar mantém o resultado identificado com o recorte anterior.
  - Com algum filtro aplicado, mostrar somente os indicadores e a tabela dos atendimentos, com uma indicação curta de que despesas e resultado líquido pertencem à visão geral. Remover os filtros e consultar restaura a visão geral no período indicado.
  - Atualizar `docs/product.md` e `docs/architecture.md` com a navegação, a semântica dos filtros e a paginação. Após verificar o fluxo completo, marcar os itens do proprietário na seção 19 de `docs/implementation-scope.md` e revisar a cobertura aplicável da seção 26.
- **Verificação** — Vitest para opções paginadas e inativas, aplicação conjunta de período e filtros, recorte aplicado versus edição, resultado vazio, retorno à visão geral e resposta anterior chegando depois de uma troca de filtros.
- **Dependências** — 3, 4 e 5.

## Verificação conjunta

Executar `make check` e `make build`. Conferir o diff com OpenAPI, código gerado, documentação e checklist. Em desktop e tela estreita, verificar navegação por teclado e conciliar os indicadores com as duas tabelas paginadas. Repetir a consulta depois de corrigir um atendimento e cancelar uma despesa paga, após mudar os filtros e com o acesso expirado. Registrar o roteiro em `docs/operations.md` junto aos fluxos financeiros existentes.
