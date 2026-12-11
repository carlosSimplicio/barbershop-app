# Atendimento sem agendamento

Proprietários e profissionais registram encaixes e chegadas espontâneas pela Agenda, com receita e comissão. O proprietário corrige o valor ou anula o registro quando houver erro.

Esta entrega continua a fase 7. Ficam para as próximas entregas: visão financeira do profissional, que conclui a fase, e os indicadores da fase 8.

**Decisões confirmadas pelo usuário, a registrar em `docs/product.md` nesta entrega:**

- **D1:** receita e comissão são reconhecidas na data em que o atendimento ocorreu, mesmo quando o proprietário o registra depois. As correções de reserva para `completed` continuam reconhecidas no instante da correção.
- **D2:** os atendimentos sem agendamento aparecem na lista diária da Agenda, em ordem cronológica com as reservas.
- **D3:** nome e telefone do cliente são opcionais.
- **D4:** a entrega inclui registro, “Corrigir valor”, “Anular” e “Histórico”.

**Premissas confirmadas pelo usuário, também a registrar em `docs/product.md` nesta entrega:**

- **P1:** nome e telefone são informados juntos ou omitidos juntos. Um telefone já cadastrado vincula o cliente existente sem alterar seu nome, como na criação interna de reservas.
- **P2:** a comissão usa a regra vigente no momento do registro, mesmo para data passada, pois não existe histórico de configurações.
- **P3:** o preço de referência é o preço atual do serviço, também para data passada. O proprietário pode ajustar o valor cobrado sem justificativa, como ao concluir.
- **P4:** o registro não ocupa horário nem valida jornada, bloqueios ou conflitos. A Agenda mostra somente o horário do atendimento, sem fim previsto.
- **P5:** profissional, serviço e associação precisam estar ativos no momento do registro, mesmo para data passada. Correção, anulação e consulta continuam disponíveis depois de uma desativação.
- **P6:** serviço, profissional, horário e cliente não são corrigidos. Para isso, o proprietário anula e registra novamente. A anulação é definitiva.
- **P7:** o profissional vê os próprios registros com valor, comissão e histórico, inclusive os lançados pelo proprietário. Ele não corrige nem anula.

### 1. Persistir atendimentos sem agendamento

- **O que:** permitir em `service_records` registros sem reserva e guardar as tentativas de criação.
- **Motivação:** manter uma única tabela para os totais financeiros, em vez de criar reservas fictícias ou uma segunda fonte de receita.
- **Onde:** nova migration em `backend/db/migrations/`; `backend/db/query/service_records.sql`; artefatos `sqlc`; novo teste de migration em `backend/integration/`; `docs/architecture.md`, “Banco de dados”; `docs/operations.md`, seção das migrations.
- **Base documental:** D1; `docs/product.md`, “Financeiro”; `docs/implementation-scope.md`, seções 3 e 16.
- **Requisitos de entrega:**
  - `appointment_id` passa a aceitar nulo em `service_records` e `service_record_corrections`.
  - O registro sem reserva guarda cliente opcional, preço de referência do serviço, instante do registro e versão própria. Uma constraint exige os campos obrigatórios desse tipo e os recusa em registros com reserva.
  - `completed_at` continua sendo a data de reconhecimento nos dois tipos. Sem reserva, ele é igual a `occurred_at`. `completed_by` é o autor do lançamento.
  - O cliente usa FK composta com `ON DELETE RESTRICT`.
  - As correções ganham uma FK para o registro e o estabelecimento que independe da reserva. A FK composta atual deixa de ser verificada quando `appointment_id` é nulo.
  - Cada versão anterior de um registro sem reserva origina no máximo uma correção.
  - Uma tabela de operações guarda chave e HMAC da solicitação, única por estabelecimento, como em `appointment_creation_operations`.
  - Um índice parcial por estabelecimento, ocorrência e identificador atende à lista diária.
  - Os registros existentes não mudam, e o backend anterior continua gravando durante o deploy. O `Down` é recusado enquanto houver registros sem reserva ou suas operações.
- **Verificação:** integração com PostgreSQL para cada recusa, referência cruzada entre estabelecimentos em registro, cliente e correção, migration sobre dados existentes e `Down` com e sem dados.

### 2. Registrar o atendimento pela API

- **O que:** entregar `POST /walk-ins`.
- **Motivação:** registrar receita e comissão de quem foi atendido sem reserva.
- **Onde:** `backend/openapi/openapi.yaml`; novos arquivos em `backend/internal/appointments/`, para compartilhar bloqueios e regras de recebimento; `backend/internal/httpapi/handler.go`; rotas com CSRF em `backend/internal/auth/middleware.go`; `docs/product.md`; `docs/architecture.md`, “Agenda Operacional”.
- **Base documental:** D1, D3 e P1 a P5; `docs/product.md`, “Financeiro” e “Clientes”.
- **Requisitos de entrega:**
  - O corpo recebe `operation_key`, profissional, serviço, `occurred_at`, `time_zone`, `expected_price_cents`, `charged_amount_cents` opcional, `payment_method` quando o valor for positivo e cliente opcional.
  - O proprietário registra para qualquer profissional, em instante atual ou passado. O profissional registra somente para si, na data civil atual ou na anterior do estabelecimento. Ele recebe `403` ao informar outro profissional ou `charged_amount_cents`.
  - Instante futuro é recusado para os dois papéis. O horário do servidor é avaliado depois dos bloqueios.
  - Um preço diferente do esperado devolve conflito com o valor vigente. Mudança de fuso e par indisponível usam os códigos da criação de reserva.
  - Valor, forma de pagamento, precedência da regra e cálculo da comissão reutilizam as funções da conclusão.
  - A transação segue a ordem de bloqueios da criação interna, revalida a credencial do autor e o direito de escrita, e grava cliente, registro, operação e marcador operacional, que fixa o fuso.
  - Repetir a solicitação com o mesmo autor, chave e dados devolve o registro, inclusive depois da meia-noite. A mesma chave com dados diferentes recebe conflito.
  - Nome, telefone e valores não aparecem em logs ou mensagens de erro.
- **Verificação:** testes unitários da data permitida por papel, incluindo a virada do dia em cada fuso aceito. Integração para os dois papéis, gratuito e pago, comissão padrão e específica, cliente ausente, novo e existente, dados parciais do cliente, par inativo, outro estabelecimento, acesso expirado, preço alterado, repetição, concorrência com mudança de comissão e primeiro dado operacional.
- **Dependências:** 1.

### 3. Incluir os atendimentos na leitura da Agenda

- **O que:** acrescentar `walk_ins` a `GET /appointments`, com paginação única para reservas e atendimentos.
- **Motivação:** mostrar o dia completo em uma só lista.
- **Onde:** OpenAPI, com o novo esquema em `OperationalAgendaResponse`; `ListOperationalAgenda` em `backend/db/query/appointments.sql`; `operational_agenda.go`, `operational_agenda_store.go` e `operational_agenda_handler.go`; `docs/architecture.md`.
- **Base documental:** D2 e P7; `docs/architecture.md`, “Agenda Operacional”.
- **Requisitos de entrega:**
  - A página é calculada sobre a união dos dois tipos, ordenada por instante e identificador. `limit`, `offset` e `has_more` contam os dois.
  - `appointments` mantém o formato atual. `walk_ins` traz identificador, versão, profissional, serviço, nome do cliente quando houver, `occurred_at`, `registered_at`, preço de referência e os dados de recebimento, com `voided_at` quando anulado. O telefone não é exposto.
  - A localização por `appointment_id` considera os atendimentos que antecedem a reserva.
  - Escopo por papel, filtro de profissional, data civil e leitura com acesso expirado valem para os dois tipos.
  - Alertas e consultas públicas não mudam.
- **Verificação:** integração para ordem intercalada, empate de instante, página só de atendimentos, continuidade entre páginas, localização de reserva após atendimentos, meia-noite repetida, filtro, papéis, outro estabelecimento e registro anulado.
- **Dependências:** 1.

### 4. Corrigir, anular e consultar o histórico

- **O que:** entregar `POST /walk-ins/{walk_in_id}/correction`, `POST /walk-ins/{walk_in_id}/void` e `GET /walk-ins/{walk_in_id}/history`.
- **Motivação:** resolver erros de lançamento com a mesma auditoria das reservas concluídas.
- **Onde:** OpenAPI; os arquivos da subtarefa 2; `operational_completion_correction.go` e `operational_completion_void.go`, para extrair o que for comum; `backend/db/query/service_records.sql` e `appointment_history.sql`; `backend/internal/httpapi/handler.go`; `backend/internal/auth/middleware.go`; `docs/product.md`; `docs/architecture.md`.
- **Base documental:** D4, P6 e P7; `docs/product.md`, “Estado e alteração de agendamentos” e “Financeiro”.
- **Requisitos de entrega:**
  - Correção e anulação são exclusivas do proprietário, exigem versão e justificativa e seguem os controles das rotas equivalentes de reserva. Registro de outro estabelecimento ou vinculado a uma reserva recebe `404`.
  - A correção recebe o recebimento completo, recalcula a comissão com a regra gravada, preserva a data de reconhecimento e avança a versão do registro. Dados iguais não geram versão nem histórico.
  - A anulação preserva os valores e bloqueia novas alterações.
  - Repetir a mesma solicitação recupera o resultado enquanto ele for a versão vigente. Versão obsoleta ou registro anulado recebe `409`.
  - O histórico mostra o registro inicial com autor e instante, as correções e a anulação, com paginação e ordem estável. O profissional consulta somente os próprios.
- **Verificação:** integração para recálculo percentual e fixo depois de mudar a configuração, pago para gratuito e o inverso, papéis, outro estabelecimento, acesso expirado, profissional desativado, versão obsoleta, repetição, correção e anulação concorrentes, reversão em caso de falha e histórico. Os testes atuais das reservas continuam passando.
- **Dependências:** 1 e 2.

### 5. Registrar pela Agenda

- **O que:** adicionar a ação “Registrar atendimento” e exibir os atendimentos na lista diária.
- **Motivação:** permitir o registro no celular logo depois do atendimento.
- **Onde:** `agenda-workspace.tsx`, com as linhas da lista extraídas para componentes próprios, e nova modal em `frontend/components/appointments/agenda-workspace/`; `AgendaReceiptFields`; `agenda-api.ts` e `agenda-display.ts` em `frontend/lib/appointments/`; tipos gerados; `docs/architecture.md`.
- **Base documental:** D2, D3 e P1 a P4; `docs/product.md`, “Experiência de uso”; `docs/architecture.md`, “Ciclo das mutações”; regra de `ModalActions` no `AGENTS.md`.
- **Requisitos de entrega:**
  - A modal pede serviço, profissional (somente ao proprietário), horário, valor, forma de pagamento e cliente opcional, com as opções de `GET /appointments/options`.
  - O horário começa no instante atual do servidor. O profissional escolhe o dia entre hoje e ontem e a hora; o proprietário escolhe data e hora. A conversão do fuso reutiliza `schedule-block-time`, incluindo horas repetidas, movido para um módulo comum.
  - O proprietário recebe o valor preenchido com o preço e pode editá-lo. Trocar o serviço atualiza o valor somente se ele não foi editado. O profissional vê o valor somente para leitura.
  - Mudança de preço mostra o valor vigente e pede nova confirmação, preservando o rascunho.
  - A linha mostra nome do cliente ou “Cliente não identificado”, “Sem agendamento”, “Concluído”, horário, valor, pagamento e comissão. Um registro anulado usa a mesma apresentação das reservas.
  - Depois do registro, a lista do dia consultado é atualizada. Se a data for outra, a confirmação informa o dia registrado.
  - Título, mensagens de lista vazia e carregamento deixam de mencionar somente agendamentos.
  - A chave da tentativa fica em memória e muda com os dados. Depois de uma falha sem resultado conhecido, rascunho e chave sobrevivem ao fechamento da modal, que atualiza a Agenda. Falha temporária, `read_only`, `401` e `password_change_required` seguem o tratamento das demais ações.
  - A ausência de `walk_ins` em uma resposta da versão anterior da API equivale a lista vazia e mantém a ação “Registrar atendimento” indisponível.
- **Verificação:** Vitest para os dois papéis, gratuito e pago, cliente ausente, parcial e completo, troca de serviço com e sem valor editado, preço alterado, falha com nova tentativa, ordem intercalada e modo somente leitura.
- **Dependências:** 2 e 3.

### 6. Operar correções e concluir a documentação

- **O que:** oferecer “Corrigir valor”, “Anular” e “Histórico” nos atendimentos sem agendamento e sincronizar documentos e checklist.
- **Motivação:** permitir que o proprietário resolva os erros sem apoio técnico.
- **Onde:** `agenda-state-modal.tsx` e `agenda-history-modal.tsx`, com a parte comum extraída para os dois tipos, e seus testes; `docs/product.md`; `docs/architecture.md`; `docs/operations.md`, “Validação local da Agenda Operacional”; `docs/implementation-scope.md`.
- **Base documental:** D4, P6 e P7.
- **Requisitos de entrega:**
  - O proprietário vê as três ações em um registro válido e somente “Histórico” em um anulado ou em modo somente leitura. O profissional vê somente “Histórico”. “Corrigir estado”, “Reagendar” e “Cancelar” não aparecem.
  - “Anular” explica que o valor sai dos totais, que não há reembolso e que erros de serviço, profissional ou horário exigem um novo registro.
  - O histórico identifica o registro inicial com autor e instante.
  - Versão obsoleta orienta a atualizar a Agenda. Foco e envio único seguem as modais atuais.
- **Verificação:** Vitest para ações por papel e situação, correção, anulação, versão obsoleta, falha com nova tentativa e os três tipos de item do histórico.
- **Dependências:** 4 e 5.

## Checklist a atualizar

- **Concluir na seção 16:** atendimento sem agendamento, ausência de nome e telefone, associação ativa, permissões do proprietário e do profissional, recusa de data futura e persistência separada de ocorrência, criação e autor.
- **Ajustar na seção 7:** registrar a integração do marcador operacional ao atendimento sem agendamento e manter pendente a integração às despesas.
- **Acrescentar na seção 14:** lista diária com reservas e atendimentos sem agendamento.
- **Manter pendente:** seção 16, exclusão de valores anulados dos totais e reconhecimento pelo regime de caixa, até existirem os indicadores.

## Riscos

- **Totais de períodos passados:** com D1, um registro retroativo altera períodos já consultados, como já ocorre em “Corrigir valor”. O histórico mostra quando o lançamento foi feito.
- **Registro em duplicidade:** a chave evita repetir a mesma tentativa, mas não impede dois lançamentos intencionais do mesmo atendimento. A lista única e “Anular” reduzem o impacto.
- **Páginas abertas durante o deploy:** a versão anterior do frontend ignora `walk_ins` e mostra menos itens por página até ser recarregada. Os dados não são afetados.
- **Desempenho:** a lista diária passa a unir duas fontes. Conferir com `EXPLAIN` que as duas usam os índices por data antes de concluir a subtarefa 3.

## Verificação conjunta

- Executar `make check` e `make build`.
- No navegador, em tela estreita, como profissional: registrar um atendimento sem cliente e outro com cliente, conferir a posição na lista e a ausência de ações de correção.
- Como proprietário: registrar um atendimento de ontem com desconto, abrir a data, corrigir a forma de pagamento, anular e conferir lista, foco e “Histórico” a cada etapa.
- Conferir que código, OpenAPI, artefatos gerados, migration, documentos e checklist descrevem o mesmo comportamento.
