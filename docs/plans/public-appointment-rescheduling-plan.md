# Reagendamento público de agendamentos

Em “Meus agendamentos”, o cliente pode trocar data, horário, profissional e serviço de uma reserva futura. A troca conserva o mesmo agendamento e só libera o horário original após confirmar o novo e registrar a alteração.

### 1. Registrar revisões de agendamentos sem perder o histórico

- **O que** — Criar uma migration Goose para versionar a reserva e persistir revisões de reagendamento.
- **Motivação** — Identificar mudanças concorrentes mesmo quando duas revisões têm o mesmo horário e preservar os termos anteriores quando o serviço mudar.
- **Onde** — `backend/db/migrations/`, `backend/db/query/appointments.sql`, `docs/architecture.md` (Banco de dados) e `docs/operations.md` (migrations e reversão).
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”. A autoria é do cliente vinculado à reserva, conforme o padrão do cancelamento público.
- **Requisitos de entrega**
  - Reservas existentes ganham versão inicial e preservam IDs, dados e histórico de cancelamento.
  - Cada revisão registra cliente autor, instante, versão e valores anteriores e novos de início, fim, serviço, profissional, preço em centavos e duração em minutos. As referências respeitam o tenant.
  - Uma chave de operação única por estabelecimento e um resumo HMAC dos dados normalizados permitem localizar a revisão confirmada sem guardar telefone ou o corpo da requisição no histórico.
  - A reversão recusa a perda de revisões já gravadas. A migration e as queries geram os artefatos do `sqlc`.
- **Verificação** — Testes com PostgreSQL real para aplicar a migration sobre reservas existentes, rejeitar referências cruzadas e chaves duplicadas e confirmar o comportamento da reversão com histórico.

### 2. Aplicar a cota própria do reagendamento

- **O que** — Criar o limitador do fluxo a partir de `platform/ratelimit`, seguindo o padrão de `cancellation_rate_limit.go`.
- **Motivação** — Limitar tentativas de descobrir ou alterar reservas sem permitir que terceiros bloqueiem a cota de um telefone específico.
- **Onde** — `backend/internal/appointments/`, `backend/cmd/api/main.go` e `docs/architecture.md` (Multi-tenancy e página pública).
- **Base documental** — Decisão confirmada de 10 tentativas por minuto e 60 por hora, somente por IP. `docs/product.md`, “Clientes”, registra o risco das cotas por telefone.
- **Requisitos de entrega**
  - As duas janelas usam um único escopo de reagendamento por IP entre estabelecimentos, independente das cotas de criação, consulta pública e cancelamento.
  - Solicitações válidas reservam cota depois da validação do corpo e antes de resolver o slug. Consultas de opções, confirmações, repetições e recusas de domínio contam no mesmo escopo. Revisão posterior: as consultas de horários passaram a usar o escopo próprio `public-appointment-rescheduling-availability`, com 60 consultas por minuto por IP.
  - O limite responde `429 rate_limited` com `Retry-After`. A chave persistida usa HMAC e não inclui telefone.
- **Verificação** — Exercitar concorrência na reserva de cota, limites das duas janelas, compartilhamento entre slugs e independência da cota de cancelamento. Verificar o wiring HTTP ao entregar cada rota.

### 3. Carregar a reserva e os destinos disponíveis para reagendar

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments/reschedule/options`, com telefone e ID da reserva no corpo.
- **Motivação** — Abrir a edição de uma reserva autorizada com os dados e a versão necessários, mantendo a resposta e a paginação da consulta pública existentes.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/appointments/`, `backend/internal/auth/middleware.go`, `backend/db/query/appointments.sql`, `backend/db/query/public_booking_options.sql` e `backend/integration/`.
- **Base documental** — `docs/product.md`, “Clientes”, “Limites configuráveis” e “Estado e alteração de agendamentos”. Decisão confirmada de permitir a troca de serviço e profissional.
- **Requisitos de entrega**
  - As três rotas de reagendamento exigem origem confiável, aceitam JSON sem sessão e usam `Cache-Control: no-store`, inclusive nas recusas. A exceção de sessão é específica para método e caminho. Cada rota recebe no corpo os dados de que precisa, como telefone, ID, versão e chave de operação, sem expô-los em URLs ou logs.
  - Em agenda ativa, reservas não encontradas para o tenant e telefone normalizado, reservas já iniciadas ou em estado final recebem o mesmo `404`. Estabelecimento ausente ou não publicável recebe a mesma resposta. Em perfil publicável com agenda inativa, a API responde `403 schedule_unavailable` antes de consultar a reserva. Uma reserva futura fora do prazo configurado recebe `409`.
  - A resposta traz fuso, dados atuais da reserva, versão opaca e pares ativos de serviço e profissional com os termos de catálogo, reutilizando o catálogo público na mesma leitura consistente. A inatividade do par original não impede carregar uma reserva válida e escolher outro par habilitado.
  - O OpenAPI e os artefatos gerados descrevem a rota e suas recusas. `docs/architecture.md` descreve publicação, escopo e respostas.
- **Verificação** — Testes HTTP com PostgreSQL para destino elegível, par original inativo, prazo exato, origem e cache, tentativa com telefone ou tenant incorreto e expiração.
- **Dependências** — Etapas 1 e 2.

### 4. Oferecer horários usando os termos do destino

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments/reschedule/availability`, com telefone, reserva, versão, serviço, profissional e data civil no corpo.
- **Motivação** — A disponibilidade da criação usa a duração atual do catálogo e conta a reserva existente como ocupação. A edição precisa usar a duração aplicável ao destino e ignorar somente a própria reserva.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/availability/`, `backend/internal/appointments/`, `backend/db/query/public_availability.sql` e `backend/integration/`.
- **Base documental** — `docs/product.md`, “Agenda e disponibilidade” e “Limites configuráveis”. Nova regra confirmada para preço e duração na troca de serviço.
- **Requisitos de entrega**
  - A leitura valida a reserva, a versão e o destino no mesmo tenant e snapshot. Apenas serviço, profissional e vínculo ativos são elegíveis para o destino.
  - Mantendo o serviço, usa preço e duração gravados na reserva. Trocando o serviço, usa os termos vigentes do serviço de destino. A consulta retorna os termos aplicados à seleção para a confirmação.
  - Usa o cálculo existente da grade de 15 minutos, fuso, janela, duração decorrida e cobertura de jornada. Desconta bloqueios vigentes e todas as outras reservas `scheduled`. A exclusão por ID é restrita à reserva previamente autorizada e não altera a consulta usada na criação.
  - OpenAPI, artefatos gerados e `docs/architecture.md` descrevem os termos, os slots e as recusas da consulta.
- **Verificação** — Testes de integração com duração alterada no catálogo, serviço de maior duração, início igual com profissional diferente, sobreposição com a própria reserva e bloqueio por outra reserva. Usar as regressões do cálculo local e da disponibilidade da criação.
- **Dependências** — Etapa 3.

### 5. Manter correta a confirmação de criação ao repetir a chave original

- **O que** — Fazer a confirmação da criação usar serviço e profissional retornados pelo backend, incluindo quando a chave original aponta para uma reserva reagendada.
- **Motivação** — `GetAppointmentCreation` já lê o intervalo e os termos atuais, mas o frontend exibe os nomes do rascunho original. Depois da troca, isso poderia apresentar uma combinação de dados de duas versões.
- **Onde** — `backend/db/query/appointments.sql`, `backend/internal/appointments/create_store.go`, `backend/openapi/openapi.yaml`, `frontend/components/establishment/public-booking/` e `docs/architecture.md` (criação pública).
- **Base documental** — Contrato de repetição da criação em `docs/product.md`, “Agenda e disponibilidade”, e `docs/architecture.md`, “Multi-tenancy e página pública”.
- **Requisitos de entrega**
  - A confirmação informa serviço, profissional, intervalo e termos da mesma versão persistida, sem expor dados adicionais do cliente.
  - A mesma chave e os mesmos dados continuam confirmando a reserva `scheduled` sem criar outra. Mantêm-se as recusas atuais para chave reutilizada com dados diferentes e reserva fora de `scheduled`.
  - Os clientes gerados e a confirmação visual consomem a projeção atualizada.
- **Verificação** — Teste HTTP de repetição com dados da reserva alterados em banco e teste Vitest em que a confirmação retornada diverge do rascunho. Executar as regressões de criação e repetição.

### 6. Confirmar a troca atomicamente e permitir repetir a tentativa

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments/reschedule` com telefone, reserva, versão anterior, destino, termos exibidos e chave de operação no corpo.
- **Motivação** — Impedir dupla ocupação, evitar que duas abas sobrescrevam alterações e recuperar uma confirmação após falha de rede.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/appointments/`, `backend/internal/availability/`, `backend/db/query/appointments.sql`, `backend/integration/`, `docs/product.md`, `docs/architecture.md` e `docs/implementation-scope.md`.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”. A decisão confirmada substitui a regra de preservar os snapshots em todo reagendamento. Só a troca de serviço aplica os termos vigentes, e o histórico conserva os termos anteriores.
- **Requisitos de entrega**
  - Após os locks, a gravação revalida propriedade, publicação, direito à agenda, versão, estado e prazo do horário original. Revalida no destino o fuso, a elegibilidade, a antecedência, o horizonte, a jornada e a ocupação, usando o relógio do servidor. A antecedência mínima exata é aceita se a reserva ainda for futura.
  - A transação mantém o lock de profissional antes do estabelecimento e da reserva, usando ordem estável quando precisar bloquear os profissionais de origem e destino. Mantém a exclusão GiST e revalida o direito à agenda antes do commit.
  - O backend usa os termos gravados para o mesmo serviço e os vigentes para um novo serviço. Se os termos exibidos do destino mudarem, devolve os valores atualizados para nova confirmação, sem mover a reserva.
  - A troca mantém ID, cliente e estado `scheduled`. Alteração da reserva, mudança de versão e inserção da revisão ocorrem juntas. Conflito de horário, erro de auditoria ou outra falha deixa a reserva e o histórico anteriores intactos. Uma confirmação sem mudança não grava revisão.
  - A repetição explícita da mesma chave e dados pode recuperar a última troca confirmada sem reaplicar a alteração, enquanto a agenda estiver ativa e a revisão ainda for a atual em `scheduled`. Reutilizar a chave com outros dados, enviar uma versão ultrapassada ou tentar recuperar uma revisão superada gera conflito sem sobrescrever a reserva.
  - OpenAPI, artefatos gerados, documentação e itens de backend do checklist registram o que a API entrega. Os itens que exigem a experiência em “Meus agendamentos” são concluídos na etapa 7.
- **Verificação** — Testes HTTP com PostgreSQL para trocas separadas e combinadas, histórico e termos antigos e novos, mudança de termos entre consulta e confirmação, prazo e trial após espera por lock, conflitos com criação e bloqueio, corrida com cancelamento, rollback e tentativas concorrentes com a mesma chave ou versão.
- **Dependências** — Etapas 1 a 5.

### 7. Editar e confirmar a reserva em “Meus agendamentos”

- **O que** — Acrescentar a ação “Reagendar” e a seleção de serviço, profissional, data e horário no fluxo público existente.
- **Motivação** — O cliente deve conferir o destino e os termos antes de confirmar e ter um caminho claro para recuperar falhas.
- **Onde** — `frontend/components/establishment/public-appointment-lookup/`, `frontend/components/establishment/public-booking/`, `frontend/lib/establishment/`, `docs/product.md`, `docs/architecture.md`, `docs/implementation-scope.md` e `docs/local-validation-checklist.md`.
- **Base documental** — `docs/architecture.md`, “Renderização e API” e “Ciclo das mutações”, e as convenções de design system do `AGENTS.md`.
- **Requisitos de entrega**
  - A ação abre a reserva selecionada e permite mudar os quatro campos. Alterar serviço ou profissional invalida a lista de horários anterior. A confirmação mostra o destino, o fuso, o preço e a duração que serão aplicados.
  - A interface reutiliza os campos, a apresentação dos slots e a formatação já usados na criação onde o contrato coincide. A modal usa `Modal` e `ModalActions`, com foco restaurado e ações de largura natural.
  - Trocar telefone, sair da página ou selecionar outro destino cancela as leituras obsoletas. Telefone, versão, escolha e chave ficam em memória. Durante o envio, a interface coordena fechamento, paginação, cancelamento e novos envios.
  - Falha temporária permite nova tentativa explícita com a mesma chave para o mesmo pedido. Termos alterados exigem revisão e nova confirmação. Horário indisponível permite escolher outro. Versão obsoleta pede nova consulta. Recusa por prazo, agenda indisponível ou cota apresenta mensagem específica, incluindo `Retry-After` quando disponível.
  - Só uma confirmação da API anuncia sucesso e mostra os dados do novo horário. A interface invalida as páginas e cursores carregados, pois o horário ordena a lista, e permite consultar novamente por ação explícita. A consulta e o cancelamento existentes continuam disponíveis conforme suas regras. O checklist público reflete a entrega completa.
- **Verificação** — Vitest para seleção, confirmação, falhas recuperáveis, respostas fora de ordem, rascunho, repetição e invalidação da paginação. Validar em tela estreita, com teclado e nos temas claro e escuro, seguindo o roteiro local.
- **Dependências** — Etapas 3, 4 e 6.

## Verificação conjunta

- Executar `make generate`, `make check` e `make build`. Revisar as diferenças entre OpenAPI, código gerado, migrations, documentação e checklist.
- No ambiente local com reserva fictícia, trocar para outro serviço, profissional e horário, conferir os termos antes e depois, consultar a reserva pelo telefone e verificar que o horário anterior volta a ficar disponível se a jornada e a ocupação permitirem. Repetir com uma falha de rede e com uma segunda aba para verificar que o histórico registra uma única troca confirmada.
