# Agenda Operacional

Proprietários e profissionais consultam e operam os agendamentos no painel, com permissões por papel, disponibilidade validada pelo backend e histórico auditável.

Todas as mutações autenticadas exigem sessão apta, origem confiável, CSRF e direito de escrita, com nova validação de tenant, papel e propriedade na transação. A leitura inclui a versão da reserva para que o backend recuse alterações feitas a partir de dados obsoletos.

### 1. Consultar os agendamentos de um dia

- **O que** — Entregar `GET /appointments` com data civil, filtro de profissional para o proprietário e paginação.
- **Motivação** — Dar à equipe uma visão diária que inclua o histórico e continue acessível após a expiração.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/appointments/`, `backend/db/query/appointments.sql` e `backend/cmd/api/main.go`.
- **Base documental** — `docs/product.md`, “Cadastro, usuários e permissões” e “Planos, assinatura e trial”. Registrar a lista diária em `docs/product.md` e o contrato em `docs/architecture.md`. Em `docs/implementation-scope.md`, mover o alerta pós-reativação da fase 6 para a fase 9 e manter seu item pendente.
- **Requisitos de entrega**
  - A data filtra pelo início do agendamento no dia civil do estabelecimento. Ao omitir a data, a API retorna o dia atual nesse fuso. A lista é ordenada por início e ID e inclui os quatro estados.
  - O proprietário consulta todos os profissionais do estabelecimento ou um profissional filtrado, inclusive inativo. O profissional consulta apenas os próprios registros.
  - O backend deriva o estabelecimento e a identidade da sessão e recusa a troca de senha obrigatória ainda pendente. A resposta inclui o fuso, `as_of` e `can_write`; trial expirado mantém a leitura.
  - A lista traz os dados necessários à agenda, como nome do cliente, profissional, serviço, intervalo, estado e referência da versão. Nomes e telefones ficam fora de URLs e logs.
- **Verificação** — Integração HTTP com os dois papéis, outro estabelecimento, senha pendente, trial expirado, paginação e limites de data em fusos distintos.

### 2. Abrir a Agenda pelo painel

- **O que** — Entregar a lista diária mobile-first em `/painel/agenda` e adicionar o link “Agenda” aos dois papéis.
- **Motivação** — Permitir que a equipe encontre e percorra os horários diretamente pelo painel.
- **Onde** — Nova rota em `frontend/app/(session)/painel/`, novos componentes em `frontend/components/appointments/`, `SessionGuard`, `OwnerPanelShell`, a área de sessão do profissional em `/testes` e `frontend/components/ui/`.
- **Base documental** — `docs/product.md`, “Experiência de uso”; `docs/architecture.md`, “Autenticação” e “Frontend”; e decisão confirmada sobre lista diária e navegação. Atualizar os documentos e os itens de consulta e apresentação da seção 14 de `docs/implementation-scope.md`.
- **Requisitos de entrega**
  - A tela abre em hoje no fuso do estabelecimento, permite escolher a data e usa a listagem autenticada de profissionais para oferecer filtro ao proprietário, inclusive por profissionais inativos.
  - Os estados aparecem em português. Horários são exibidos no fuso do estabelecimento, com deslocamento quando necessário para distinguir ocorrências repetidas.
  - A tela comunica carregamento, lista vazia, falha com nova tentativa e modo somente leitura. Respostas de outra data, filtro ou sessão não reaparecem após a troca de contexto.
  - A rota admite os dois papéis com sessão apta. A navegação acrescenta “Agenda” e preserva os destinos atuais de login e troca de senha.
- **Verificação** — Vitest para navegação por data, filtro por papel, estados de leitura, troca de sessão e respostas fora de ordem. Conferir tela estreita e navegação por teclado.
- **Dependências** — 1.

### 3. Oferecer profissionais e serviços elegíveis à equipe

- **O que** — Entregar `GET /appointments/options` para alimentar a criação e o reagendamento.
- **Motivação** — Mostrar as combinações disponíveis com as permissões da agenda.
- **Onde** — `backend/internal/appointments/`, `backend/db/query/public_booking_options.sql`, novas queries autenticadas e OpenAPI.
- **Base documental** — `docs/product.md`, “Serviços e profissionais inativos” e “Estado e alteração de agendamentos”. Registrar o contrato em `docs/architecture.md`.
- **Requisitos de entrega**
  - A resposta oferece apenas profissionais, serviços e vínculos ativos do estabelecimento e informa preço em centavos e duração em minutos.
  - O proprietário consulta os destinos elegíveis de qualquer profissional do estabelecimento. O profissional recebe somente os serviços oferecidos por ele.
  - Reservas já existentes continuam identificáveis na agenda mesmo quando sua combinação sai das opções.
- **Verificação** — Integração HTTP com vínculos inelegíveis, profissionais inativos, isolamento por estabelecimento e restrição do profissional à própria oferta.

### 4. Consultar horários internos disponíveis

- **O que** — Entregar `GET /appointments/availability` para uma combinação e data, com contexto da reserva ao reagendar.
- **Motivação** — Mostrar os horários em que a operação cabe antes de solicitar a gravação.
- **Onde** — `backend/internal/availability/`, `backend/internal/appointments/create_store.go`, `backend/internal/appointments/rescheduling.go`, queries de agenda e OpenAPI.
- **Base documental** — `docs/product.md`, “Limites configuráveis” e “Estado e alteração de agendamentos”. Documentar o início a partir do instante atual para destinos internos e o contrato de disponibilidade.
- **Requisitos de entrega**
  - Horários começam a partir de agora, em intervalos de 15 minutos, com jornada cobrindo toda a duração e sem sobreposição com bloqueios ou outras reservas do profissional.
  - A consulta interna funciona sem publicação da página e sem antecedência, horizonte ou prazo aplicáveis ao cliente. A consulta pública conserva seus limites e respostas.
  - Ao reagendar, o backend autoriza a reserva de origem antes de excluí-la do próprio cálculo de ocupação. Para o mesmo serviço usa os termos registrados; para outro serviço usa os termos vigentes.
  - Reutilizar o cálculo comum de jornada e ocupação. O helper atual de gravação monta a janela pública dentro da checagem, então a janela deve ser passada de acordo com o fluxo, preservando o cálculo comum e as políticas públicas.
- **Verificação** — Testes unitários para fronteiras e duração; integração HTTP para dia sem horários, bloqueios, ocupação, exclusão só da reserva autorizada e diferenças entre as janelas pública e interna.
- **Dependências** — 3.

### 5. Criar um agendamento interno pela API

- **O que** — Entregar `POST /appointments` com confirmação da reserva e chave idempotente.
- **Motivação** — Gravar um único agendamento válido mesmo quando a confirmação se perde ou há concorrência.
- **Onde** — `backend/internal/appointments/`, `backend/internal/clients/`, `backend/internal/entitlements/`, queries de agendamentos e OpenAPI.
- **Base documental** — `docs/product.md`, “Clientes” e “Limites configuráveis”; `docs/implementation-scope.md`, seção 14. Documentar o contrato e a origem interna em `docs/architecture.md`.
- **Requisitos de entrega**
  - O proprietário reserva para qualquer profissional elegível do estabelecimento. O profissional reserva somente para si. A escrita exige direito ativo, sessão apta, origem confiável e CSRF.
  - Nome e telefone entram pelo corpo. O backend normaliza a identidade e vincula o cadastro existente pelo telefone no mesmo estabelecimento, preservando seu nome e histórico.
  - Elegibilidade, fuso, termos e ocupação são revalidados antes da confirmação. A reserva grava preço e duração vigentes, cliente e marcador operacional na mesma transação.
  - Repetir a mesma solicitação autorizada confirma a mesma reserva. Uma disputa pelo mesmo horário deixa uma única ocupação válida, inclusive quando a outra escrita vem da página pública.
- **Verificação** — Integração HTTP para papéis, idempotência, termos alterados, bloqueio concorrente, disputa com criação pública e preservação do cliente e do marcador em uma recusa.
- **Dependências** — 3 e 4.

### 6. Criar um agendamento pela Agenda

- **O que** — Adicionar “Novo agendamento” com seleção de serviço, profissional, dia e horário e campos de nome e telefone.
- **Motivação** — Permitir que a equipe registre uma reserva e confira os termos antes de salvar.
- **Onde** — `frontend/components/appointments/`, `frontend/lib/`, cliente OpenAPI tipado e `Modal`, `ModalActions` e `useMutationRequest`.
- **Base documental** — `docs/product.md`, “Clientes”; `docs/architecture.md`, “Ciclo das mutações”. Registrar o fluxo e o cumprimento da criação interna no checklist da seção 14.
- **Requisitos de entrega**
  - O formulário respeita o papel, mostra o fuso, o preço e a duração, e invalida horários obsoletos ao trocar a seleção.
  - A confirmação bloqueia envios concorrentes. Falha temporária preserva o rascunho e permite repetir a mesma tentativa. Termos alterados exigem nova confirmação.
  - A agenda reflete apenas a reserva confirmada. Uma recusa de escrita coloca os controles pertinentes em modo somente leitura.
- **Verificação** — Vitest para troca de seleção, proibição de envio duplicado, reconfirmação dos termos, erro temporário e atualização da lista com a resposta confirmada.
- **Dependências** — 2 e 5.

### 7. Reagendar sem perder o horário original em caso de falha

- **O que** — Entregar `POST /appointments/{appointment_id}/reschedule` e estender o histórico de revisões para registrar o usuário autor das alterações internas.
- **Motivação** — Trocar data, horário e demais opções autorizadas mantendo o mesmo agendamento e o histórico.
- **Onde** — `backend/internal/appointments/rescheduling_write.go`, novo caso de uso autenticado, `backend/db/query/appointments.sql`, nova migration Goose e OpenAPI.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos” e a regra de snapshots. Atualizar a exceção documentada para aplicar os termos vigentes quando proprietário ou profissional troca o serviço e registrar as permissões e o destino temporal confirmados.
- **Requisitos de entrega**
  - O proprietário pode mudar data, horário, profissional e serviço. O profissional pode mudar data, horário e serviço somente nas próprias reservas, mantendo o profissional.
  - O destino aceita início a partir de agora. A origem continua elegível enquanto estiver `scheduled`, inclusive após o início previsto. O novo par precisa estar ativo e oferecer o serviço.
  - Quando o serviço permanece, conservar preço e duração mesmo se o profissional mudar. Ao trocar o serviço, aplicar os termos vigentes confirmados, sem edição manual do preço ou da duração.
  - Revalidar sessão, direito, versão, termos e ocupação, com bloqueios na ordem já usada pelo reagendamento público. A mudança e a revisão são atômicas e guardam autor, data, intervalos, profissional, serviço e termos anteriores e novos. Falha mantém o horário original.
  - Repetições da mesma operação não duplicam revisões. A migration preserva as revisões públicas existentes e distingue o usuário autor interno do cliente autor público.
- **Verificação** — Integração HTTP para transferência indevida, troca de serviço pelos dois papéis, destino com conflito, versão obsoleta, repetição e concorrência com operações públicas.
- **Dependências** — 4.

### 8. Reagendar pela Agenda

- **O que** — Abrir o editor de reagendamento a partir da reserva da lista.
- **Motivação** — Apresentar os destinos e termos que a equipe pode confirmar.
- **Onde** — `frontend/components/appointments/`, cliente OpenAPI tipado e componentes reutilizáveis do seletor de horários e das modais.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”; `docs/architecture.md`, “Ciclo das mutações”. Registrar o fluxo e o cumprimento do reagendamento interno no checklist.
- **Requisitos de entrega**
  - O profissional pode selecionar outro serviço da própria oferta; o proprietário pode selecionar outro profissional e serviço de um par elegível.
  - A confirmação mostra o destino com fuso, preço e duração aplicáveis. Intervalos ou termos alterados durante a operação exigem revisão explícita.
  - O formulário mantém o rascunho após falha temporária e orienta carregar a versão atual quando a reserva muda. Sucesso atualiza a agenda pela confirmação do backend.
- **Verificação** — Vitest para campos por papel, mudança de termos, conflito de versão, repetição explícita e confirmação de uma reserva movida para outro dia.
- **Dependências** — 2, 6 e 7.

### 9. Cancelar com justificativa e autoria

- **O que** — Entregar `POST /appointments/{appointment_id}/cancellation` e a ação “Cancelar agendamento” no painel.
- **Motivação** — Liberar a ocupação da reserva com um registro auditável da decisão.
- **Onde** — `backend/internal/appointments/block_cancellation.go`, novo caso de uso autenticado, `appointment_state_changes` em nova migration Goose, OpenAPI e `frontend/components/appointments/`.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”; `docs/implementation-scope.md`, seção 14. Documentar e marcar os itens concluídos de cancelamento e justificativa.
- **Requisitos de entrega**
  - A ação cancela apenas reservas `scheduled` dentro do escopo do papel. O prazo público de cancelamento não se aplica à equipe.
  - A API exige justificativa textual válida, reaproveita a validação do cancelamento por bloqueio quando o contrato coincide e registra usuário, instante e transição na mesma transação.
  - A migration admite auditoria direta de um usuário e preserva as origens de cliente e bloqueio. Disputas com outra alteração ou repetição da mesma tentativa preservam um único histórico para cada transição efetiva.
  - A modal solicita justificativa e usa `ModalActions`. A reserva permanece na agenda com o estado confirmado.
- **Verificação** — Integração HTTP para escopo, justificativa vazia, reserva já iniciada, concorrência e histórico existente; Vitest para erro, novo envio e estado confirmado.
- **Dependências** — 2.

### 10. Registrar não comparecimento a partir do início

- **O que** — Entregar `POST /appointments/{appointment_id}/no-show` e a confirmação “Não compareceu” no painel.
- **Motivação** — Resolver uma falta na agenda com autoria e sem efeitos financeiros.
- **Onde** — `backend/internal/appointments/`, queries de estados, OpenAPI e `frontend/components/appointments/`.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”; `docs/implementation-scope.md`, seção 14. Registrar o limite no início previsto e manter os itens que também exigem conclusão pendentes para a fase 7.
- **Requisitos de entrega**
  - A operação aceita uma reserva `scheduled` a partir do início previsto, inclusive no instante exato, dentro do escopo do papel.
  - A transição grava ator e instante atomicamente, mantém a reserva consultável e não gera receita ou comissão.
  - O painel usa a referência de tempo da API para oferecer a ação somente para a reserva elegível com direito de escrita, mesmo quando o relógio do dispositivo diverge. A interface apresenta o estado final retornado pela API.
- **Verificação** — Testes unitários para a fronteira temporal, integração HTTP para papéis e transições concorrentes e Vitest para disponibilidade da ação e estado confirmado.
- **Dependências** — 2 e 9.

### 11. Corrigir um estado final pela Agenda

- **O que** — Entregar `POST /appointments/{appointment_id}/state-correction` e o formulário de correção exclusivo do proprietário.
- **Motivação** — Corrigir cancelamentos e faltas, com trilha de auditoria e recuperação segura do horário.
- **Onde** — `backend/internal/appointments/`, `backend/db/query/appointments.sql`, nova migration Goose se necessária para registrar a versão do cancelamento público, OpenAPI e `frontend/components/appointments/`.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”; fases 6 e 7 de `docs/implementation-scope.md`. Registrar as transições entregues e deixar as transições que envolvem `completed` para a operação financeira.
- **Requisitos de entrega**
  - Somente o proprietário corrige `canceled` ou `no_show`, com versão atual e justificativa. Uma correção para `no_show` respeita o início previsto. `completed` fica disponível para leitura.
  - Retornar a `scheduled` exige início estritamente futuro e revalidação da disponibilidade do intervalo registrado, incluindo a proteção contra ocupação concorrente.
  - Estado anterior e novo, ator, instante e justificativa ficam registrados na mesma transação. Uma correção sem mudança efetiva não acrescenta histórico.
  - Restaurar uma reserva invalida comandos da versão anterior. A repetição do cancelamento público só confirma a alteração da versão correspondente; uma ocorrência pública antiga não confirma um cancelamento interno posterior.
- **Verificação** — Integração HTTP para ausência de permissão, conflito no horário original, histórico em transição concorrente e cancelamento público antes e depois da restauração; Vitest para confirmação e versão desatualizada.
- **Dependências** — 4, 9 e 10.

### 12. Consultar o histórico de uma reserva

- **O que** — Entregar `GET /appointments/{appointment_id}/history` e uma visualização de histórico na Agenda.
- **Motivação** — Explicar as alterações de horário e estado e identificar a origem registrada.
- **Onde** — `backend/internal/appointments/`, tabelas de mudanças de estado e revisões, OpenAPI e `frontend/components/appointments/`.
- **Base documental** — `docs/product.md`, “Estado e alteração de agendamentos”; seção 14 de `docs/implementation-scope.md`. Documentar a visualização e atualizar o item de histórico.
- **Requisitos de entrega**
  - A leitura paginada respeita tenant e papel e permanece disponível em modo somente leitura.
  - O histórico apresenta os horários, termos e estados anteriores e novos, a autoria e o instante, com justificativa quando existente. Cancelamentos pelo cliente ou por bloqueio seguem identificáveis.
  - A apresentação usa o fuso do estabelecimento, protege dados pessoais de contato e comunica histórico vazio ou leitura indisponível.
- **Verificação** — Integração HTTP com revisões públicas e internas e acesso fora do escopo; Vitest para histórico, erros e apresentação das origens.
- **Dependências** — 2, 7, 9 e 11.

### 13. Mostrar o impacto antes de desativar um profissional

- **O que** — Entregar `GET /professionals/{professional_id}/deactivation-impact` e mostrar a contagem na confirmação existente.
- **Motivação** — Informar o proprietário sobre as reservas futuras que ficarão ligadas ao profissional inativo.
- **Onde** — `backend/internal/professionals/`, queries de agendamentos, OpenAPI e `frontend/components/professionals/professional-deactivation-panel/`.
- **Base documental** — `docs/product.md`, “Serviços e profissionais inativos”. Documentar a contagem prévia e manter a anotação correspondente no checklist.
- **Requisitos de entrega**
  - A consulta do proprietário conta somente reservas futuras `scheduled` do profissional no mesmo estabelecimento.
  - A confirmação apresenta a contagem atual, inclusive zero, antes de liberar o envio. Se a leitura falhar, a confirmação oferece nova tentativa.
  - Desativar preserva os agendamentos, os vínculos e o comportamento existente de revogação de sessões.
- **Verificação** — Integração HTTP para escopo, contagem e desativação com reservas; Vitest para impacto, falha de leitura e retomada da confirmação.

### 14. Mostrar o impacto antes de desativar um serviço

- **O que** — Entregar `GET /services/{service_id}/deactivation-impact` e mostrar a contagem na confirmação existente.
- **Motivação** — Informar o proprietário sobre as reservas futuras que ficarão ligadas ao serviço inativo.
- **Onde** — `backend/internal/catalog/`, queries de agendamentos, OpenAPI e `frontend/components/catalog/offering-status-action/`.
- **Base documental** — `docs/product.md`, “Serviços e profissionais inativos”. Documentar a contagem prévia do serviço e atualizar o checklist correspondente.
- **Requisitos de entrega**
  - A consulta do proprietário conta somente reservas futuras `scheduled` do serviço no mesmo estabelecimento.
  - A confirmação apresenta a contagem antes de liberar a desativação, com nova tentativa em caso de falha.
  - Desativar preserva os agendamentos, os vínculos e os snapshots de preço e duração.
- **Verificação** — Integração HTTP para escopo, contagem por serviço e preservação das reservas; Vitest para exibição da contagem e falha recuperável.

### 15. Sinalizar reservas futuras ligadas a itens inativos

- **O que** — Entregar `GET /appointments/alerts` e expor os alertas na Agenda do proprietário.
- **Motivação** — Permitir que o proprietário encontre e trate os agendamentos impactados após a desativação.
- **Onde** — `backend/internal/appointments/`, queries de agendamentos, OpenAPI e `frontend/components/appointments/`.
- **Base documental** — `docs/product.md`, “Serviços e profissionais inativos”; `docs/implementation-scope.md`, seção 14. Atualizar a documentação e marcar a entrega do alerta de inatividade.
- **Requisitos de entrega**
  - A leitura paginada identifica reservas futuras `scheduled` do estabelecimento ligadas a serviço ou profissional inativo. Uma reserva impactada pelos dois aparece uma vez, com as duas causas.
  - “Abrir dia” carrega a página da reserva na data e no profissional correspondentes, inclusive em modo somente leitura. O alerta desaparece quando a causa é resolvida ou a reserva deixa de atender ao critério.
  - A ação de desativação preserva os agendamentos e gera apenas comunicação interna ao proprietário.
- **Verificação** — Integração HTTP para os dois tipos de impacto, mudança de estado e isolamento; Vitest para a listagem de alertas, abertura direta em uma página posterior e leitura com acesso expirado.
- **Dependências** — 2, 13 e 14.

## Verificação conjunta

- Atualizar o OpenAPI com os contratos autenticados e regenerar o código Go, os tipos TypeScript e os artefatos do `sqlc` nas subtarefas correspondentes. Aplicar migrations reais sobre dados existentes e conferir reversão sem descartar histórico.
- Executar `make check` e `make build`. A integração HTTP usa Testcontainers e PostgreSQL real. Incluir as regressões dos fluxos públicos e bloqueios e conferir a concorrência entre operações da equipe e do cliente.
- Conferir temas, foco, estados responsivos e modais da Agenda no navegador. Atualizar `frontend/app/design-system` para os componentes ou estados compartilhados introduzidos.
- Conferir a consistência entre OpenAPI, comportamento, `docs/product.md`, `docs/architecture.md` e `docs/implementation-scope.md`. A conclusão do atendimento e o efeito financeiro ficam na fase 7. O alerta pós-reativação fica na fase 9, junto da assinatura.
