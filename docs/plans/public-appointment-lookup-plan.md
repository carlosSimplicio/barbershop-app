# Consulta pública de agendamentos

Na página pública do estabelecimento, o cliente informa o telefone e consulta seus próximos agendamentos, inclusive durante a expiração do trial ou da assinatura. Cancelamento e reagendamento seguem em entregas próprias.

### 1. Aplicar cotas independentes à consulta por telefone

- **O que** — Preparar a reserva atômica das cotas da consulta, reutilizando o armazenamento PostgreSQL e as chaves HMAC do rate limiter.
- **Motivação** — Limitar buscas em massa por origem e consultas repetidas do mesmo telefone por origens diferentes. O telefone informado identifica o cadastro para a busca e pode ser conhecido por terceiros.
- **Onde** — `backend/internal/platform/ratelimit/`, composição em `backend/cmd/api/main.go` e `docs/operations.md`, seção “Manutenção dos dados de autenticação”.
- **Base documental** — `docs/product.md`, seção “Clientes”, e `docs/architecture.md`, regras de rate limiting. Cotas confirmadas para esta entrega.
- **Requisitos de entrega**
  - O escopo da consulta admite até 10 buscas por minuto e 60 por hora por IP em janelas móveis compartilhadas entre estabelecimentos. Para cada telefone normalizado em um estabelecimento, admite até 5 buscas por 15 minutos, mesmo entre IPs diferentes.
  - Cada busca válida, inclusive de outra página de resultados, passa pela cota antes de consultar publicação ou agendamentos. A contagem de tentativas admitidas independe do resultado. Ao esgotar uma cota, devolver `429 rate_limited` com `Retry-After` para a maior espera aplicável.
  - Usar chaves HMAC distintas por dimensão, incluindo o slug canônico e imutável na chave do telefone. Persistir somente os hashes, com a mesma decisão de tempo e a reserva das duas dimensões na mesma transação.
  - Permitir políticas diferentes por dimensão no rate limiter compartilhado e preservar as cotas dos fluxos existentes. Documentar o volume de eventos da nova rota e sua inclusão na retenção já planejada.
- **Verificação** — Testes Go para limites e janelas por dimensão. Testes PostgreSQL para simultaneidade, rotação de slugs no mesmo IP, mesmo telefone sob IPs distintos e isolamento da cota do telefone entre estabelecimentos. Preservar as regressões dos limites existentes.

### 2. Retornar próximos agendamentos do estabelecimento pelo telefone

- **O que** — Entregar `POST /api/v1/public/establishments/{slug}/appointments/lookup` como consulta anônima paginada, usando `POST` para enviar o telefone no corpo.
- **Motivação** — Permitir que o cliente reencontre uma reserva futura sem conta ou verificação e limitar os dados retornados.
- **Onde** — `backend/openapi/openapi.yaml`, `backend/internal/appointments/`, `backend/internal/auth/middleware.go`, `backend/internal/httpapi/handler.go`, `backend/cmd/api/main.go`, `backend/db/query/appointments.sql`, `backend/db/migrations/` e `backend/integration/`.
- **Base documental** — `docs/product.md`, seções “Clientes”, “Localização” e “Serviços e profissionais inativos”, e `docs/architecture.md`, seção “Multi-tenancy e página pública”. Formato dos resultados e leitura após expiração confirmados para esta entrega.
- **Requisitos de entrega**
  - Aceitar apenas JSON de tamanho limitado com telefone brasileiro fixo ou celular com DDD e cursor opcional. Reutilizar `phone.NormalizeBrazilian`. A exceção de sessão vale para o método e caminho exatos, exige origem confiável e aplica `Cache-Control: no-store` inclusive em erros. Manter telefone e dados da consulta fora de URLs, logs e mensagens de erro.
  - Resolver o slug com `PublicEstablishmentResolver`. Estabelecimento ausente ou não publicável recebe a mesma resposta `404`. Em estabelecimento publicável, cliente inexistente e cliente sem próximos agendamentos recebem o mesmo `200` com lista vazia.
  - Restringir a consulta ao estabelecimento resolvido e ao cadastro que corresponde ao telefone. Retornar somente registros `scheduled` com início estritamente posterior à referência de tempo do servidor. Preservar a leitura após expiração e incluir reservas válidas mesmo que serviço, profissional ou vínculo estejam inativos.
  - Responder com o fuso IANA do estabelecimento e, por item, somente UUID do agendamento, nomes do serviço e do profissional e início em UTC. Usar o mesmo snapshot para publicação, fuso e resultados. A leitura preserva os registros de clientes e agendamentos.
  - Retornar até 20 itens por página, em ordem crescente de início e UUID. Usar cursor opaco sobre essa ordenação no corpo e indicar quando há próxima página, sem consulta de contagem total. Aplicar os mesmos filtros de estabelecimento, telefone, estado e horário em todas as páginas. Criar migration Goose para o índice parcial de agendamentos `scheduled` por estabelecimento, cliente, início e UUID.
  - Regenerar os artefatos de Go, SQL e TypeScript. Atualizar produto e arquitetura com o contrato entregue e marcar os itens aplicáveis do checklist junto com a interface.
- **Verificação** — Testes HTTP com PostgreSQL real para formatos equivalentes de telefone, mesmo telefone em estabelecimentos distintos, estados e fronteiras de tempo, perfil indisponível, par inativo, trial expirado, respostas vazias equivalentes, ordenação com horários iguais, paginação e projeção mínima. Cobrir corpo inválido ou excessivo, origem recusada, `no-store` e cota aplicada também a buscas vazias. Conferir o plano da consulta no PostgreSQL com dados representativos.
- **Dependências** — 1.

### 3. Exibir a consulta na página pública

- **O que** — Adicionar um formulário mobile-first para buscar e navegar pelos próximos agendamentos na página canônica do estabelecimento.
- **Motivação** — Oferecer um ponto de entrada para encontrar reservas, inclusive quando o catálogo estiver vazio, indisponível ou com falha temporária.
- **Onde** — `frontend/app/[establishmentSlug]/page.tsx`, novo componente em `frontend/components/establishment/`, `frontend/lib/establishment/`, `publicApiFetch`, `BrazilianPhoneField` e componentes de lista do design system.
- **Base documental** — `docs/product.md`, seções “Clientes” e “Experiência de uso”, `docs/architecture.md`, seção “Renderização e API”, e `docs/implementation-scope.md`, seção 13.
- **Requisitos de entrega**
  - Exibir a consulta no perfil público independentemente do catálogo. Usar `BrazilianPhoneField` e enviar a busca somente após ação explícita do cliente, diretamente à API Go pelo cliente público tipado, com credenciais omitidas.
  - Apresentar serviço, profissional e início no fuso do estabelecimento, ordenados e paginados conforme a API. Distinguir horários locais repetidos pelo deslocamento. Oferecer estados acessíveis de carregamento, lista vazia, limite atingido e falha temporária com nova tentativa explícita.
  - Manter telefone, cursor e resultados somente em memória. Ao editar o telefone, trocar de estabelecimento ou sair do fluxo, cancelar a busca obsoleta e descartar seus resultados. Somente a resposta da requisição vigente atualiza a lista.
  - Reutilizar o design system e documentar qualquer novo componente ou estado visual na referência React. Atualizar a descrição do fluxo no produto e na arquitetura. Marcar os itens concluídos da consulta no checklist e registrar separadamente a cobertura de segurança da consulta e a que ainda depende das alterações públicas.
- **Verificação** — Testes unitários Vitest para busca explícita, paginação, fuso, lista vazia, resposta tardia após troca do telefone, limite e nova tentativa. Conferir o fluxo em tela estreita e por teclado.
- **Dependências** — 2.

## Verificação conjunta

Executar `make generate`, `make check` e `make build`. Conferir a consistência entre OpenAPI, código gerado, diff, testes e documentação dos fluxos públicos de consulta e criação.
