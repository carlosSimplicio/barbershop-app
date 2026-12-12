# Visão financeira do profissional

O profissional consulta, em um intervalo de datas, os próprios atendimentos concluídos com valor cobrado, forma de pagamento e comissão, além dos indicadores do período. A visão é somente leitura.

Esta entrega conclui a fase 7. A API já atende o proprietário, que poderá consultar todos os profissionais ou filtrar por um deles. A interface do proprietário, as despesas e o painel geral ficam para a fase 8, que reutilizará esta consulta.

**Decisões confirmadas pelo usuário, a registrar em `docs/product.md` nesta entrega:**

- **D1:** o período é um intervalo livre de datas civis, com início e fim inclusivos, no fuso do estabelecimento.
- **D2:** os registros anulados aparecem na lista como “Anulado”, com valor e comissão originais indicados como desconsiderados, e não compõem os indicadores.
- **D3:** os indicadores são a quantidade de atendimentos concluídos, o faturamento dos próprios atendimentos, o total de comissões e o ticket médio.
- **D4:** a consulta tem escopo por papel. O profissional recebe somente os próprios registros. O proprietário recebe todos os registros do estabelecimento ou os de um profissional. Nesta entrega, somente o profissional tem interface.

**Premissas confirmadas pelo usuário, registradas em `docs/product.md` nesta entrega:**

- **P1:** sem período informado, a consulta vai do primeiro dia do mês corrente até o dia atual, no fuso do estabelecimento.
- **P2:** o intervalo admite no máximo 366 dias, e o fim não pode ser anterior ao início. Datas futuras são aceitas e simplesmente não têm registros.
- **P3:** regra já decidida para todo o estabelecimento, não apenas para esta visão: um registro pertence ao período pela data de reconhecimento (`completed_at`). O painel do proprietário na fase 8 deve usar a mesma regra. Para reservas, é o instante da conclusão ou da correção para `completed`. Para atendimentos sem agendamento, é o instante em que ocorreram. “Corrigir valor” preserva essa data.
- **P4:** atendimentos gratuitos válidos contam na quantidade e entram com R$ 0,00 no faturamento, como determina a regra do ticket médio.
- **P5:** o ticket médio é arredondado para o centavo pela regra de metade para cima, a mesma da comissão. Sem atendimentos, é zero.
- **P6:** a lista é ordenada da data de reconhecimento mais recente para a mais antiga, com paginação. Os indicadores cobrem o período inteiro, não apenas a página.
- **P7:** cada item mostra data e hora, serviço, cliente identificado ou “Cliente não identificado”, origem (reserva ou sem agendamento), valor cobrado, forma de pagamento e comissão. O telefone do cliente não aparece. Serviço e cliente usam o nome atual, como na Agenda.
- **P8:** a consulta continua disponível com o acesso expirado.
- **P9:** a página fica em `/painel/meus-atendimentos` com o título “Meus atendimentos”, mobile-first, e é acessível pela navegação do profissional.

### 1. Indexar e consultar os registros por período

- **O que:** criar índices e queries `sqlc` para listar registros e somar indicadores por estabelecimento, profissional opcional e intervalo de reconhecimento.
- **Motivação:** atender lista e indicadores com o mesmo filtro, sem varrer os registros do estabelecimento.
- **Onde:** nova migration em `backend/db/migrations/`; `backend/db/query/financial_records.sql`; artefatos `sqlc`; `docs/architecture.md`, “Banco de dados”; `docs/operations.md`, seção das migrations.
- **Base documental:** D2 a D4, P3 e P6; `docs/product.md`, “Financeiro” e “Indicadores financeiros”.
- **Requisitos de entrega:**
  - Índices por `(establishment_id, completed_at, id)` e `(establishment_id, professional_id, completed_at, id)`, com `CREATE INDEX` comum, como as demais migrations de índice do projeto.
  - A query da lista inclui registros válidos e anulados, com serviço, profissional, cliente opcional e origem, enumerando as colunas e sem o telefone.
  - A query dos indicadores soma somente registros com `voided_at` nulo e devolve quantidade, faturamento e comissões. O ticket médio é calculado no domínio.
  - Lista e indicadores são lidos no mesmo snapshot `REPEATABLE READ`, junto com o fuso, como na Agenda. A consulta não lê o direito de escrita, pois a visão é somente leitura.
- **Verificação:** integração com PostgreSQL para fronteiras do intervalo, registros anulados, outro estabelecimento e outro profissional. Conferir com `EXPLAIN` que as duas queries usam os novos índices.

### 2. Regras de período e indicadores

- **O que:** validar o intervalo civil e calcular o período padrão e o ticket médio. A conversão para instantes fica nas queries, com a técnica de data civil da Agenda.
- **Motivação:** manter as regras testáveis sem HTTP nem PostgreSQL e prontas para o painel do proprietário.
- **Onde:** novo slice `backend/internal/finance/`, registrado em `docs/architecture.md`, “Visão financeira”, na subtarefa 3, junto do endpoint que o expõe.
- **Base documental:** D1, D3, P1, P2 e P5.
- **Requisitos de entrega:**
  - O período padrão, o limite de 366 dias e a ordem das datas ficam em constantes do domínio, reutilizadas na validação e nas mensagens.
  - As queries limitam o índice em UTC com um dia de margem e conferem a data civil de `completed_at` no fuso, como a Agenda, o que mantém meias-noites repetidas ou inexistentes no dia correto. Esse requisito é atendido pelas queries entregues na subtarefa 1.
  - O ticket médio é zero sem atendimentos e, nos demais casos, arredonda com metade para cima.
- **Verificação:** testes unitários de período padrão, limite, ordem inválida, fronteiras do período padrão em fusos aceitos e ticket médio com empate de arredondamento e sem atendimentos. O handler recusa datas vazias, malformadas ou repetidas e identifica o campo nos testes de integração da subtarefa 3.

### 3. Expor a consulta pela API

- **O que:** entregar `GET /service-records` com `start_date`, `end_date`, `professional_id` opcional, `limit` e `offset`.
- **Motivação:** servir a página do profissional agora e o painel do proprietário na fase 8.
- **Onde:** `backend/openapi/openapi.yaml`; handler e store no slice da subtarefa 2; `backend/internal/httpapi/handler.go`; tipos gerados no frontend; `docs/architecture.md`.
- **Base documental:** D1 a D4, P1 a P8; regras universais de isolamento no `AGENTS.md`.
- **Requisitos de entrega:**
  - Exige sessão autenticada e apta. O profissional recebe `403` ao enviar `professional_id` de outro profissional e pode omiti-lo. O proprietário pode omiti-lo ou informar qualquer profissional do próprio estabelecimento, inclusive inativo. Um profissional de outro estabelecimento resulta em lista vazia, como no filtro da Agenda, sem revelar existência.
  - Período inválido recebe `400 validation_failed` no campo correspondente.
  - A resposta traz o período efetivo, o fuso, os indicadores do período inteiro, a página de registros e `has_more`. Cada registro traz identificador, origem com `appointment_id` quando houver, profissional, serviço, nome do cliente quando identificado, `occurred_at`, `completed_at`, valor cobrado, forma de pagamento quando houver, comissão e `voided_at` quando anulado.
  - Leitura com acesso expirado e `Cache-Control: no-store`. Nome, valores e identificadores de cliente não aparecem em logs.
- **Verificação:** integração para os dois papéis, filtro do proprietário, recusa ao profissional, outro estabelecimento, acesso expirado, período padrão, intervalo inválido e acima do limite, registros de reserva e sem agendamento, gratuito, corrigido e anulado, reserva corrigida de `canceled` para `completed` reconhecida no instante da correção, e paginação estável com empate de instante.
- **Dependências:** 1 e 2.

### 4. Página “Meus atendimentos”

- **O que:** criar `/painel/meus-atendimentos` para o profissional, com intervalo de datas, indicadores e lista paginada.
- **Motivação:** permitir que o profissional confira atendimentos e comissões sem depender do proprietário.
- **Onde:** nova rota em `frontend/app/(session)/painel/meus-atendimentos/`; novo componente em `frontend/components/`; cliente da API e formatação em `frontend/lib/`; link na navegação do profissional; `frontend/app/design-system` para qualquer componente ou variante nova, como cards de indicadores; `docs/architecture.md`.
- **Base documental:** D1 a D3, P1, P6, P7 e P9; `docs/product.md`, “Experiência de uso”; contratos de mutação e consulta em `docs/architecture.md`.
- **Requisitos de entrega:**
  - Os campos de início e fim começam vazios e usam o período efetivo devolvido pela API. Um intervalo inválido mostra erro no campo sem consultar. A validação de conveniência espelha as constantes do backend.
  - Os cards mostram quantidade, faturamento, comissões e ticket médio em BRL. Um período sem registros mostra zero e um estado vazio próprio.
  - A lista usa os componentes do design system. Um registro anulado mostra “Anulado” e os valores como desconsiderados, como na Agenda.
  - Consultas obsoletas são descartadas ao trocar período ou página. Uma falha preserva o período e permite nova tentativa.
  - Datas no fuso do estabelecimento e textos em `pt-BR`. A página não oferece ações de alteração.
  - O proprietário que acessar a rota é encaminhado à área própria, pois sua interface chega na fase 8.
- **Verificação:** Vitest para período padrão, intervalo inválido, indicadores, lista com reserva, sem agendamento, gratuito e anulado, estado vazio, paginação, falha com nova tentativa e descarte de resposta obsoleta.
- **Dependências:** 3.

### 5. Concluir a documentação

- **O que:** registrar as decisões e premissas, a API e a página, e atualizar o checklist.
- **Onde:** `docs/product.md`, “Financeiro”, “Indicadores financeiros” e “Experiência de uso”; `docs/architecture.md`; `docs/operations.md`, se houver validação local ou cuidado na migration; `docs/implementation-scope.md`.
- **Dependências:** 1 a 4.

## Checklist a atualizar

- **Concluir na seção 16:** reconhecimento pelo regime de caixa e exclusão dos valores anulados dos totais, cobertos pela consulta e pelos testes desta entrega.
- **Concluir na seção 17:** exibição das comissões calculadas sem pagamento, liquidação, fechamento ou saldo.
- **Concluir na seção 19:** visão financeira somente leitura do profissional e ausência de despesas, resultado geral e dados de colegas na visão do profissional.
- **Manter na seção 15:** os itens de não processar pagamento e de não coletar dados de cartão continuam como restrições do MVP. Nenhum fluxo entregue os viola.
- **Manter pendente:** painel do proprietário, filtros por serviço e forma de pagamento e indicadores de despesas e resultado líquido, na fase 8.

## Riscos

- **Totais retroativos:** atendimentos registrados depois e correções de estado alteram períodos já consultados. A lista mostra a data de reconhecimento, e o histórico na Agenda mostra quando o lançamento foi feito.
- **Intervalos longos:** a soma de até 366 dias de um estabelecimento cresce com o volume. Os índices da subtarefa 1 e o limite do período mantêm o custo previsível. Medir com `EXPLAIN` em volume representativo.
- **Nomes atuais:** serviço e cliente renomeados aparecem com o nome atual em registros antigos, como na Agenda. Isso não altera valores.

## Verificação conjunta

- Executar `make check` e `make build`.
- No navegador, em tela estreita, como profissional: conferir o mês corrente, mudar o intervalo, paginar e conferir um registro anulado e um gratuito.
- Como proprietário, corrigir o valor de um atendimento e anular outro na Agenda, e conferir como profissional que os indicadores mudam e o anulado continua listado.
- Conferir que código, OpenAPI, artefatos gerados, migration, documentos e checklist descrevem o mesmo comportamento.
