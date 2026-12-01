# Bloqueios pontuais de agenda

Permitir que o proprietário gerencie bloqueios dos profissionais do próprio estabelecimento e que cada profissional gerencie os seus, com intervalos no fuso do estabelecimento e histórico preservado.

### 1. Persistir bloqueios e seu histórico

- **O que** — Criar uma migration Goose para os bloqueios e o histórico de alterações.
- **Motivação** — Preservar a identidade e os intervalos anteriores, inclusive após edição, cancelamento ou desativação do profissional.
- **Onde** — Nova migration em `backend/db/migrations/`, testes de schema em `backend/integration/` e seções de banco e migrations em `docs/architecture.md` e `docs/operations.md`.
- **Base documental** — `docs/product.md`, “Localização” e “Agenda e disponibilidade”, além da decisão confirmada de preservar o histórico.
- **Requisitos de entrega**
  - Cada bloqueio tem UUID, FK composta para o profissional do mesmo estabelecimento, início e fim em `timestamptz`, motivo opcional e metadados de criação e cancelamento.
  - O histórico registra os valores anteriores e novos, o autor e o instante de cada alteração. Suas referências também são restritas ao estabelecimento.
  - A migration preserva cadastros e jornadas existentes. Seu `Down` recusa descartar bloqueios ou histórico gravado.
- **Verificação** — Aplicar migrations reais em PostgreSQL, testar recusa de referência entre estabelecimentos e verificar rollback com tabela vazia e com registros.

### 2. Consultar bloqueios por profissional

- **O que** — Entregar `GET /api/v1/professionals/{professional_id}/schedule-blocks` com consulta paginada de vigentes e futuros ou do histórico.
- **Motivação** — Exibir os intervalos e os direitos de acesso antes de liberar alterações no painel.
- **Onde** — `backend/openapi/openapi.yaml`, novo slice em `backend/internal/professionals/`, queries em `backend/db/query/`, composição em `backend/internal/httpapi/handler.go` e `backend/cmd/api/main.go`, testes HTTP em `backend/integration/` e `docs/architecture.md`.
- **Base documental** — `docs/architecture.md`, “API contract-first” e “Jornada semanal”, e decisões confirmadas sobre permissões, histórico e visibilidade do motivo.
- **Requisitos de entrega**
  - O proprietário consulta profissionais ativos e inativos do próprio estabelecimento. O profissional consulta somente a si mesmo após eventual troca obrigatória de senha. Alvos fora desse escopo retornam `404`.
  - A resposta informa o fuso IANA, `can_write` e itens paginados em ordem estável. A consulta padrão lista vigentes e futuros por início crescente. O histórico lista encerrados e cancelados pelo instante de encerramento ou cancelamento, dos mais recentes aos mais antigos.
  - Cada item informa início, fim, situação e motivo opcional. Trial expirado mantém a consulta com `can_write: false`.
- **Verificação** — Cobrir por HTTP a lista vazia, a paginação, as fronteiras entre as situações, o acesso após expiração e as recusas entre profissionais e estabelecimentos.
- **Dependência** — 1.

### 3. Criar bloqueio e fixar o fuso na mesma transação

- **O que** — Entregar `POST /api/v1/professionals/{professional_id}/schedule-blocks` com validação do intervalo no fuso do estabelecimento.
- **Motivação** — Registrar uma indisponibilidade e impedir que uma mudança concorrente de fuso altere o significado dos horários informados.
- **Onde** — OpenAPI, slice de bloqueios, `backend/internal/auth/middleware.go`, `backend/db/query/onboarding.sql`, `backend/integration/`, seção “Localização” de `docs/product.md`, `docs/architecture.md` e escopos 3 e 7 de `docs/implementation-scope.md`.
- **Base documental** — `docs/product.md`, “Localização” e “Agenda e disponibilidade”, `docs/architecture.md`, “Banco de dados”, e decisões confirmadas de precisão de minuto, sobreposição, duração e motivo.
- **Requisitos de entrega**
  - A API aceita início a partir do instante atual e fim posterior, com precisão de minuto no fuso do estabelecimento. Aceita dia inteiro, vários dias, sobreposição e horários fora da jornada semanal.
  - O motivo é texto interno opcional de até 250 pontos de código Unicode. Ausência, `null` ou valor vazio após remover espaços nas extremidades significam ausência de motivo. O conteúdo fica no corpo e na resposta autenticada, protegido de URLs, logs e mensagens de erro.
  - A gravação usa origem confiável, CSRF e direito central de escrita, com o mesmo escopo da consulta. Sob bloqueio, a autoedição revalida estado ativo e a versão autenticada da credencial. A escrita é revalidada após as esperas pelos bloqueios.
  - A gravação lê o fuso sob `LockEstablishmentOperationalWrite`, recusa um formulário preenchido para outro fuso e usa `MarkEstablishmentOperationalDataStarted` na mesma transação. Falha preserva o marcador anterior.
  - Repetir a mesma criação com a mesma chave de operação preserva o registro criado. Uma criação deliberada com outra chave pode ter o mesmo intervalo.
- **Verificação** — Testes unitários de intervalo e motivo. Integração HTTP para permissões, CSRF, repetição concorrente, expiração durante espera, rollback e corrida com alteração de fuso.
- **Dependência** — 2.

### 4. Editar bloqueio com histórico

- **O que** — Entregar `PATCH /api/v1/professionals/{professional_id}/schedule-blocks/{block_id}` com atualização parcial.
- **Motivação** — Corrigir um bloqueio sem apagar os horários anteriores ou reescrever a parte de um intervalo que já ocorreu.
- **Onde** — OpenAPI, slice e queries de bloqueios, middleware de autenticação, testes HTTP e seções de agenda em `docs/product.md` e `docs/architecture.md`.
- **Base documental** — Regras confirmadas para edição antes e depois do início e `docs/architecture.md`, “Campos opcionais e atualizações parciais”.
- **Requisitos de entrega**
  - Antes do início, permite alterar início, fim e motivo. Em andamento, preserva o início e permite alterar o fim para um instante futuro e atualizar o motivo. Encerrados e cancelados são somente leitura.
  - Campos omitidos preservam o valor. `null` limpa o motivo e é inválido para horários. Validação e situação do bloqueio são avaliadas novamente na transação.
  - A edição usa o mesmo escopo e proteção de escrita da criação. Grava a alteração e seu histórico atomicamente. Repetir os mesmos valores preserva o registro e o histórico.
- **Verificação** — Cobrir CSRF, valores omitidos, limpeza do motivo, transição entre futuro e vigente durante espera, recusa de alterações no histórico e atomicidade da revisão.
- **Dependência** — 3.

### 5. Cancelar bloqueio sem apagar o registro

- **O que** — Entregar `POST /api/v1/professionals/{professional_id}/schedule-blocks/{block_id}/cancellation`.
- **Motivação** — Encerrar uma indisponibilidade futura ou em andamento preservando a informação original.
- **Onde** — OpenAPI, slice e queries de bloqueios, middleware de autenticação, testes HTTP e seções de agenda em `docs/product.md` e `docs/architecture.md`.
- **Base documental** — Decisão confirmada para cancelamento de vigentes e futuros, com histórico somente para leitura.
- **Requisitos de entrega**
  - Cancelamento registra autor e instante e move o item para o histórico. Preserva início, fim, motivo, revisões e o marcador do estabelecimento.
  - Bloqueio encerrado não pode ser cancelado. Repetir o cancelamento de um bloqueio já cancelado devolve o mesmo resultado, sem registrar outro evento.
  - A operação usa o mesmo escopo e proteção de escrita da criação. Edição e cancelamento concorrentes usam o mesmo bloqueio de linha e reavaliam a situação antes de gravar.
- **Verificação** — Cobrir cancelamento futuro e em andamento, repetição, recusa após encerramento e corrida com edição por HTTP em PostgreSQL.
- **Dependência** — 4.

### 6. Exibir a lista no painel e em “Minha jornada”

- **O que** — Criar uma interface compartilhada de consulta e conectá-la aos dois pontos de entrada aprovados.
- **Motivação** — Dar acesso a vigentes, futuros e histórico sem duplicar a interface entre papéis.
- **Onde** — Novo componente em `frontend/components/professionals/`, cliente tipado em `frontend/lib/professionals/`, `professionals-workspace.tsx`, `frontend/app/(session)/painel/minha-jornada/own-schedule.tsx` e a documentação dos fluxos em `docs/product.md` e `docs/architecture.md`.
- **Base documental** — Pontos de entrada confirmados e `docs/architecture.md`, “Jornada semanal”, “Frontend” e “Estado”.
- **Requisitos de entrega**
  - Na edição do profissional, “Bloqueios” abre uma `Modal` própria que preserva o rascunho cadastral e devolve foco ao acionador. Em “Minha jornada”, a seção usa a identidade da sessão.
  - Reutiliza o design system para alternar entre vigentes e futuros e histórico, com paginação, carregamento, vazio, erro e nova tentativa. Exibe intervalos no fuso retornado pela API e o motivo como texto simples, quando presente.
  - O painel informa o modo somente leitura, cancela consultas obsoletas e remove o conteúdo protegido após `401`.
- **Verificação** — Testes Vitest dos dois pontos de entrada, troca de profissional e filtro, leitura após expiração, restauração da referência de foco e respostas obsoletas.
- **Dependência** — 2.

### 7. Criar bloqueios pelo painel

- **O que** — Adicionar um formulário compartilhado para cadastrar bloqueios com campos de início, fim e motivo.
- **Motivação** — Permitir registrar indisponibilidade nas duas entradas do painel.
- **Onde** — Componente de bloqueios, cliente em `frontend/lib/professionals/`, `frontend/components/ui/`, `frontend/app/design-system/` caso seja introduzida uma variante, e documentação de produto e arquitetura.
- **Base documental** — Decisões sobre intervalos e motivo e `docs/architecture.md`, “Ciclo das mutações”.
- **Requisitos de entrega**
  - O formulário usa início e fim com datas independentes e precisão de minuto no fuso exibido. O campo opcional de motivo mostra seu limite de 250 caracteres.
  - O formulário usa `ModalActions` e `useMutationRequest`, impede envios concorrentes, envia CSRF e reutiliza a chave na nova tentativa explícita da mesma criação.
  - A interface confirma e sincroniza somente respostas válidas. Uma recusa `read_only` bloqueia alterações, inclusive nas ações coordenadas da tela que abriu a modal.
- **Verificação** — Testes Vitest de criação por vários dias, modo somente leitura, falha e nova tentativa com a mesma chave.
- **Dependências** — 3 e 6.

### 8. Editar um bloqueio existente pelo painel

- **O que** — Reutilizar o formulário de criação para editar o registro selecionado.
- **Motivação** — Permitir corrigir horários e motivo com os mesmos controles, conforme a situação do bloqueio.
- **Onde** — Formulário e cliente de bloqueios, `docs/product.md` e `docs/architecture.md`.
- **Base documental** — Decisão confirmada para edição de bloqueios futuros e em andamento e `docs/architecture.md`, “Ciclo das mutações”.
- **Requisitos de entrega**
  - O formulário abre com os dados do registro. Para bloqueios em andamento, mantém início somente para leitura. O histórico exibe exclusivamente consulta.
  - Envia apenas campos alterados e usa `null` para limpar o motivo. Atualiza a lista a partir da resposta confirmada e preserva o rascunho quando a edição falha.
- **Verificação** — Testes Vitest de edição futura e em andamento, limpeza do motivo, falhas e preservação do rascunho.
- **Dependências** — 4 e 7.

### 9. Confirmar cancelamento no painel

- **O que** — Adicionar a ação de cancelamento para bloqueios vigentes ou futuros e reconciliar a documentação de entrega.
- **Motivação** — Evitar cancelamento acidental e mostrar a situação confirmada depois da operação.
- **Onde** — Componente de bloqueios, cliente tipado, `docs/product.md`, `docs/architecture.md` e `docs/implementation-scope.md`, escopo 12.
- **Base documental** — Decisão confirmada de cancelamento com histórico e regras de `Modal`, `ModalActions` e mutações em `docs/architecture.md`.
- **Requisitos de entrega**
  - A confirmação identifica o intervalo, oferece “Confirmar” e “Cancelar” e usa os mesmos direitos e coordenação de mutações da edição. Cancelar a confirmação fecha a modal sem enviar requisição.
  - Após sucesso, o item sai da lista de vigentes e futuros e aparece no histórico. Falha temporária mantém o item e libera nova tentativa ou fechamento. A recusa `block_read_only` desabilita o envio e reconcilia a lista, com fechamento disponível.
  - Produto, arquitetura, OpenAPI e checklist descrevem a entrega real. O item de bloqueios pontuais do escopo 12 é concluído. O cálculo de disponibilidade e sua integração com os agendamentos seguem como etapas posteriores do MVP.
- **Verificação** — Testes Vitest para confirmação, falha, sucesso, retorno de foco e indisponibilidade da ação em histórico ou somente leitura.
- **Dependências** — 5, 6 e 8.

### Verificação conjunta

- Regenerar com `make generate` a cada mudança em OpenAPI ou SQL e verificar a consistência dos artefatos no diff.
- Executar `make check` e `make build`. Exercitar no navegador as duas entradas com teclado e em tela pequena, incluindo intervalo de vários dias, edição em andamento e cancelamento.
- Revisar o diff e os fluxos com foco em isolamento entre estabelecimentos, confidencialidade do motivo, concorrência com o fuso e preservação do histórico.
