# Checklist de validação local

Roteiro manual das funcionalidades já entregues. Execute os fluxos na ordem indicada: os cadastros e dados de uma etapa são reaproveitados nas próximas. Marque um item somente após observar o resultado esperado; os checkboxes começam vazios e não representam verificações já executadas.

As referências são [escopo implementado](implementation-scope.md), [regras do produto](product.md), [arquitetura](architecture.md), [operação](operations.md) e [OpenAPI](../backend/openapi/openapi.yaml). Atualize este roteiro quando uma nova funcionalidade for entregue.

A página pública permite escolher e confirmar um agendamento e usar “Meus agendamentos” para consultar, cancelar e reagendar reservas elegíveis pelo telefone. A agenda operacional, os atendimentos, as comissões, o financeiro e a contratação ou renovação de assinatura permanecem em escopos futuros.

## Como executar e preparar os dados

Use somente dados fictícios. Escolha um sufixo exclusivo por rodada, como `rodada-01`, para evitar colisões com execuções anteriores. Nunca registre senhas, cookies, tokens ou links completos de e-mail nas evidências.

| Identificação no roteiro           | Dados a preparar                                                      | Uso                                                |
| ---------------------------------- | --------------------------------------------------------------------- | -------------------------------------------------- |
| Proprietário A / estabelecimento A | E-mail `owner-a-rodada-01@example.test`, slug `validacao-a-rodada-01` | Fluxo principal e expiração ao final               |
| Profissional A                     | E-mail `professional-a-rodada-01@example.test`                        | Senha temporária, edição, desativação e reativação |
| Proprietário B / estabelecimento B | E-mail `owner-b-rodada-01@example.test`, slug `validacao-b-rodada-01` | Isolamento entre estabelecimentos                  |
| Proprietário pendente              | Outro e-mail e slug exclusivos; deixar sem confirmar                  | Respostas genéricas e confirmação obrigatória      |

Mantenha o proprietário A no navegador principal, o profissional em outro navegador/perfil e o proprietário B em um terceiro perfil quando necessário. Abas do mesmo perfil compartilham cookies e não representam sessões independentes. Uma janela anônima sem login serve para conferir a página pública.

Deixe as ferramentas de desenvolvimento abertas nas abas Rede e Aplicação. Para testes técnicos, use um cliente HTTP com cookie jar local e as mesmas regras de origem e CSRF do navegador. Todos os endpoints citados abaixo têm prefixo `/api/v1`.

As proteções de abuso continuam ativas durante o roteiro. Cadastro, reenvio e recuperação também contabilizam solicitações aceitas; tentativas de contas diferentes compartilham a dimensão de IP. Se receber `429`, aguarde `Retry-After` e retome o passo, sem limpar tabelas. No login, sucessos não apagam as falhas anteriores. Separe rodadas quando necessário para não confundir limitação com defeito funcional.

## Fluxo 1 — Subir o ambiente e abrir a plataforma

- [ ] Conferir Docker com Compose e `make` disponíveis. Para comandos executados no host, conferir as versões de Go e Node fixadas no [README](../README.md#stack-fixada).
- [ ] Se `.env` ainda não existir, copiar `.env.example` para `.env`, executar `make auth-keys` e preencher as cinco variáveis geradas. Preservar a configuração de um ambiente já existente e manter os segredos fora de arquivos versionados.
- [ ] Executar `make compose-config`: a composição deve ser válida.
- [ ] Executar `make dev` e aguardar PostgreSQL, backend, frontend, Caddy e Mailpit. A tarefa `logo-storage-init` deve terminar com sucesso; os serviços permanentes devem ficar saudáveis.
- [ ] Em outro terminal, executar `make migrate-up`: todas as migrations devem ser aplicadas sem apagar dados. Se o ambiente já estava ligado com código antigo, reconstruir o backend conforme os comandos abaixo.
- [ ] Confiar na CA local do Caddy seguindo o [README](../README.md#início-rápido), reiniciar o navegador e abrir `https://localhost:8443` sem erro de certificado.
- [ ] Abrir `http://localhost:8088`: deve redirecionar para HTTPS. Abrir `http://127.0.0.1:8025`: o Mailpit deve estar disponível.
- [ ] Consultar `GET /health`: esperar `200` com `{"status":"ok"}`. Conferir que `/api/v1` chega ao Go e as páginas chegam ao Next.js.
- [ ] Abrir `/` sem sessão: conferir textos em português, layout em tela estreita e links para cadastro e login. A home não deve disparar consulta de sessão ou outra chamada à API.
- [ ] Abrir diretamente `/painel/profissionais`, `/painel/servicos`, `/painel/configuracoes` e `/testes` sem sessão: o conteúdo protegido não deve aparecer e o destino deve ser `/login`.

Atualização de ambiente existente, com `make dev` ativo:

```sh
make migrate-up
docker compose -f compose.yaml -f compose.dev.yaml up -d --build --no-deps backend
```

## Fluxo 2 — Cadastrar o proprietário A e confirmar o e-mail

- [ ] Da home, abrir `/cadastro`. Conferir nome, slug com prefixo visual `/`, e-mail, senha e quatro fusos: Brasília, Amazônia, Acre e Fernando de Noronha.
- [ ] Com a emulação de fuso do navegador, conferir seleção de um fuso brasileiro suportado e fallback para `America/Sao_Paulo` quando o dispositivo estiver em outro fuso. Escolher o fuso desejado antes do envio.
- [ ] Tentar nome vazio, e-mail inválido e slug inválido: menos de 3 ou mais de 63 caracteres, maiúsculas, espaços ou hífen nas extremidades. Conferir erros junto aos campos e ausência de cadastro parcial.
- [ ] Tentar um slug reservado, como `painel`: deve ser recusado sem impedir que a rota da plataforma continue acessível.
- [ ] Validar a política de senha: aceitar de 8 a 32 pontos de código e recusar valores menores/maiores, espaços e caracteres invisíveis como `U+200B` e `U+FEFF`, sem aparar ou normalizar silenciosamente a entrada. Não exigir combinação obrigatória de maiúsculas, números e símbolos.
- [ ] Cadastrar A com dados válidos e exclusivos: esperar `202`, orientação para conferir o e-mail e possibilidade de pedir novo link. O cadastro não deve iniciar sessão nem apresentar o trial como iniciado.
- [ ] Antes de confirmar, tentar login com a senha correta: deve exigir confirmação e oferecer reenvio. Usar essa opção e conferir a nova mensagem no Mailpit.
- [ ] Abrir o link anterior: deve ser recusado como inválido/expirado. Abrir o mais recente: o token deve desaparecer do endereço antes das chamadas de API e seguir somente no corpo de `POST /auth/email-confirmation/verify`.
- [ ] Conferir confirmação `200`, sessão iniciada e entrada por `/painel`, seguida de `/painel/configuracoes`, pois ainda não existe logo.
- [ ] Abrir `/painel/profissionais` diretamente mesmo sem logo: o proprietário deve conseguir acessar a lista vazia e o cadastro.
- [ ] Pela navegação, abrir `/testes` e consultar sessão e estabelecimento: conferir papel `owner`, nome, slug, fuso e trial ativo. A janela UTC deve durar exatamente 14 × 24 horas a partir da confirmação.
- [ ] Tentar reutilizar o link consumido em perfil sem sessão: deve ser recusado, sem nova sessão e sem reiniciar o trial.
- [ ] Pela API, solicitar confirmação para e-mail ausente e para A já confirmado: retornar o mesmo `202` sem corpo, sem nova confirmação ou novo trial. Respeitar o limite de tentativas do escopo.
- [ ] Tentar outro cadastro com o e-mail de A, inclusive com variação de caixa, e depois com o slug de A: conferir conflito específico no campo correspondente e ausência de um segundo estabelecimento parcial.
- [ ] Criar a conta pendente da tabela e mantê-la sem confirmar para os testes posteriores de recuperação e respostas genéricas.

## Fluxo 3 — Configurar A e publicar sua página

- [ ] Voltar a `/painel/configuracoes`: conferir os dados persistidos, o slug somente leitura e a indicação de que falta logo para publicar.
- [ ] Alterar nome e fuso enquanto `time_zone_editable` for verdadeiro; salvar e recarregar. Conferir persistência. Criar serviços ou profissionais não deve, por si só, bloquear o fuso: o bloqueio está ligado a dados operacionais futuros.
- [ ] Preencher descrição e endereço fictícios, telefone fixo com DDD e salvar. Recarregar: conferir textos e telefone com máscara nacional, embora a API normalize com código do país.
- [ ] Trocar para celular com DDD: conferir a máscara de 11 dígitos. Tentar telefone incompleto e entrada além do tamanho permitido; não deve persistir valor inválido.
- [ ] Conferir limites de nome de 120 pontos de código e descrição/endereço de 500. Testar excesso também pela API para garantir validação do backend.
- [ ] Adicionar redes usando as seis opções disponíveis: Instagram, Facebook, X, YouTube, TikTok e LinkedIn. Conferir prefixo HTTPS fixo, exigência de sufixo, botões de adicionar/remover e máximo de cinco links simultâneos.
- [ ] Salvar links em uma ordem conhecida, recarregar e conferir destinos e ordem. Pela API, tentar URL HTTP, URL com credenciais e mais de cinco links: recusar sem salvar parcialmente outros campos enviados no mesmo PATCH.
- [ ] Pela API, preparar um link HTTPS válido incompatível com o prefixo do editor, como uma página empresarial do LinkedIn. Abrir as configurações e alterar somente outro campo: o link legado deve ser preservado integralmente até substituição ou remoção explícita.
- [ ] Preencher antecedência mínima e prazo de alteração com `0` minutos e horizonte com `30` dias: zero deve ser preservado nos campos de minutos. Horizonte zero, negativos e frações devem ser recusados.
- [ ] Limpar os três limites e salvar: a API deve retornar ausência de restrição (`null`), sem substituir por zero. Recarregar e conferir os campos vazios.
- [ ] Salvar apenas um campo e inspecionar o PATCH: somente campos alterados devem ser enviados; os demais valores devem permanecer intactos.
- [ ] Antes do primeiro upload, abrir `/{slug-de-A}` sem sessão: deve mostrar página não encontrada. `GET /public/establishments/{slug-de-A}` também deve retornar `404`.
- [ ] Selecionar PNG, JPEG ou WebP válido: a pré-visualização deve ocupar o lugar do logo. Limpar a seleção antes de enviar: voltar a “Nenhum arquivo selecionado”, sem publicar ou remover imagem.
- [ ] Selecionar novamente e enviar: esperar `204`, limpeza do seletor e da pré-visualização temporária, consulta atualizada e opção “Abrir página pública”. O upload deve usar multipart com CSRF e boundary definido pelo navegador.
- [ ] Abrir a página pública sem sessão: conferir nome, logo, descrição, endereço, telefone e links preenchidos, sem seções vazias ou controles de agendamento.
- [ ] Inspecionar o HTML recebido: nome e conteúdo público devem vir renderizados pelo servidor, com título e URL canônica corretos. O logo deve ter texto alternativo identificando o estabelecimento.
- [ ] Conferir que a API pública expõe somente os campos informativos preenchidos, sem usuários, e-mail do proprietário, trial, limites de agenda, chave de storage ou caminho interno do logo.
- [ ] Limpar descrição, endereço, telefone e redes no painel; salvar e reabrir a página pública. As seções correspondentes devem desaparecer. Preencher novamente os dados que serão usados nas próximas etapas.
- [ ] Usar texto simples contendo marcação, como `<strong>Teste</strong>`, na descrição: a página deve mostrar texto, sem interpretar HTML.
- [ ] Acessar `/painel` com logo já publicado: deve encaminhar a `/painel/profissionais`. Repetir após novo login.

## Fluxo 4 — Substituir o logo e validar recusas e cache

Pré-condição: A publicável e duas imagens válidas de conteúdos diferentes. Separar também arquivo SVG, arquivo truncado, imagem acima de 2 MiB e imagem com dimensão acima de 4.096 pixels.

- [ ] Consultar `GET /public/establishments/{slug-de-A}/logo` sem sessão: conferir bytes da imagem, MIME derivado do conteúdo, `Content-Length`, `X-Content-Type-Options: nosniff`, `Cache-Control: public, no-cache` e `ETag`.
- [ ] Repetir com `If-None-Match` igual ao ETag recebido: esperar `304` sem corpo.
- [ ] Selecionar uma segunda imagem e cancelar a seleção: manter o logo publicado. Selecionar novamente e enviar: conferir substituição no painel e na página pública, usando o mesmo endereço de imagem.
- [ ] Repetir a consulta com o ETag antigo: esperar `200`, novos bytes e novo ETag.
- [ ] Tentar SVG, arquivo truncado ou conteúdo incompatível com um formato aceito: recusar, preservar o logo publicado e limpar seleção/pré-visualização após recusa definitiva.
- [ ] Tentar imagem acima de 2.097.152 bytes e outra acima de 4.096 × 4.096 pixels: recusar. Se o frontend impedir o envio, repetir pela API; excesso de tamanho deve retornar `413`.
- [ ] Conferir pela API que extensão e `Content-Type` informados pelo cliente não bastam para aceitar conteúdo inválido; o backend deve inspecionar os bytes.
- [ ] Conferir que não existe ação de remoção do logo publicado e que a resposta não revela nome interno ou caminho de arquivo.

## Fluxo 5 — Cadastrar profissionais e editar o perfil

Pré-condição: proprietário A autenticado com trial ativo. Mantenha-o neste perfil e use outro navegador/perfil para o fluxo do profissional.

- [ ] Abrir `/painel/profissionais`: conferir lista vazia inicialmente e botão `+` liberado somente após confirmação de `can_write`. Os campos de cadastro devem aparecer apenas na modal.
- [ ] Clicar em `+` no canto superior direito, alinhado ao título “Profissionais”: abrir a modal “Cadastrar profissional”, com foco no título. Preencher um rascunho, fechar por `×` e reabrir: preservar os campos somente em memória.
- [ ] Tentar nome vazio, nome acima de 120 pontos de código, e-mail inválido e senha temporária fora da política: conferir erros sem criar cadastro parcial.
- [ ] Cadastrar profissional A com nome contendo espaços nas extremidades, e-mail exclusivo e senha temporária válida: esperar `201`, nome normalizado na lista, estado ativo e senha limpa do formulário.
- [ ] Conferir que a resposta contém apenas ID, nome, e-mail e estado ativo, sem senha, hash ou sessão. A senha temporária não deve ser recuperável pela interface.
- [ ] Tentar cadastrar novamente com o mesmo e-mail, inclusive mudando a caixa: conferir conflito no e-mail, sem duplicação.
- [ ] Abrir “Editar” pelo lápis: a modal deve carregar o registro persistido, mostrar e-mail somente leitura e botões “Salvar”/“Cancelar” lado a lado e alinhados à direita na mesma linha do rodapé, inclusive em tela estreita. Conferir estado no topo e ação de desativar/reativar à direita na mesma linha, antes dos campos, inclusive em tela estreita. Salvar sem alterações não deve enviar PATCH.
- [ ] Alterar o nome e cancelar: não gravar e devolver foco à ação de origem ou à lista. Reabrir e salvar outro nome: lista e editor devem mostrar o registro confirmado, preservando ID, e-mail, estado e credencial.
- [ ] Durante cadastro ou edição em andamento, tentar outro envio ou mudança de página: os controles conflitantes devem permanecer bloqueados e não gerar mutações simultâneas.
- [ ] Conferir paginação sem itens duplicados ou de outro estabelecimento. Para poucas entradas, usar a API com `limit=1&offset=0` e `offset=1`; para testar os controles do painel, preparar mais de 20 profissionais fictícios com e-mails exclusivos.

## Fluxo 6 — Primeiro acesso e troca de senha do profissional

- [ ] No perfil separado, entrar em `/login` com o profissional A e sua senha temporária: abrir `/testes`, exibir a exigência de troca e manter a consulta do estabelecimento indisponível.
- [ ] Antes da troca, consultar `GET /auth/me`: retornar a identidade com `password_change_required: true`. Tentar `GET /establishment`: recusar o acesso ao domínio.
- [ ] Informar senha inválida e depois a mesma temporária: recusar, com erro no campo e sem remover a exigência de troca.
- [ ] Antes de concluir a troca, abrir uma segunda sessão independente do profissional, para conferir sua revogação.
- [ ] Definir senha válida diferente da temporária: esperar `204`, atualização de `/auth/me`, desaparecimento do formulário e liberação da consulta do estabelecimento de A.
- [ ] Na segunda sessão anterior, consultar `/auth/me`: esperar `401`. A sessão usada na troca deve continuar válida.
- [ ] Sair e tentar login com a temporária anterior: recusar. Entrar com a nova senha: aceitar sem exigir outra troca.
- [ ] Tentar abrir as páginas de profissionais, serviços e configurações: o profissional deve voltar a `/testes`; chamadas diretas à API desses recursos administrativos devem ser recusadas mesmo após a troca.

## Fluxo 7 — Desativar e reativar o profissional

Pré-condição: sessão do profissional A aberta em outro perfil e proprietário A em `/painel/profissionais`.

- [ ] Na modal de edição do profissional, abrir “Desativar”: conferir uma segunda modal com identificação e aviso de perda de acesso. Cancelar: manter estado e sessão do profissional.
- [ ] Reabrir e confirmar: lista e editor devem mostrar inativo, preservando nome, e-mail e ID. Se houver rascunho de nome no editor, ele deve ser preservado sem ser publicado na lista.
- [ ] Consultar a sessão anterior do profissional: esperar `401`; novo login com a senha anterior deve ser recusado.
- [ ] Consultar e editar o nome do profissional inativo: deve continuar possível com escrita ativa. Pela API, repetir a desativação: retornar o estado inativo com segurança, sem excluir o registro.
- [ ] Na modal de edição do profissional inativo, abrir “Reativar”: conferir uma segunda modal, preencher senha temporária e cancelar. Reabrir: a entrada deve estar vazia.
- [ ] Reativar com senha temporária válida: esperar `200`, lista/editor ativos e campo de senha limpo. Sessões antigas continuam inválidas.
- [ ] Entrar como profissional: exigir nova troca obrigatória; recusar senha definitiva igual à temporária e aceitar outra válida.
- [ ] Repetir o ciclo de desativação e reativação usando, como temporária, a senha vigente antes da desativação: a reativação deve aceitar a repetição, mas o primeiro acesso continua exigindo uma senha diferente dela.
- [ ] Pela API, tentar reativar um profissional já ativo: esperar `409 professional_already_active`, sem trocar sua senha ou revogar sua sessão válida.
- [ ] Com duas sessões do proprietário, abrir reativação enquanto inativo; concluir em uma e enviar na outra. A segunda deve informar o conflito e exigir consulta do estado, sem anunciar que sua senha foi aplicada.

## Fluxo 8 — Criar, editar, desativar e reativar serviços

- [ ] Como proprietário A, abrir `/painel/servicos`: conferir estado vazio ou lista com nome, preço BRL, duração e estado. O cadastro deve estar inicialmente fechado; ao abrir a modal, conferir os limites visíveis dos campos.
- [ ] Clicar em `+` no canto superior direito, alinhado ao título “Serviços”: abrir a modal “Cadastrar serviço”. Conferir teclado, foco no título e preservação do rascunho ao fechar e reabrir.
- [ ] Cadastrar serviço gratuito com duração vazia: esperar `201`, estado ativo, preço `R$ 0,00` e duração de 30 minutos.
- [ ] Cadastrar outro serviço com preço `35,90` e duração `17`: conferir `price_cents: 3590`, duração preservada e apresentação em BRL. Não exigir duração múltipla de 15.
- [ ] Cadastrar nome repetido: permitir. Conferir normalização de espaços nas extremidades e limite de 120 pontos de código sem nome vazio ou caractere NUL.
- [ ] Digitar preços `0,01` e `99999,99`, sem separador de milhar: aceitar exatamente e apresentar o maior como `R$ 99.999,99` na lista. Tentar negativo, excesso de duas casas e valor acima desse teto: recusar sem arredondar silenciosamente.
- [ ] Testar duração `1` e `1440`: aceitar. Tentar `0`, `1441`, negativa e fracionária: recusar. Pela API, omissão ou `null` no cadastro devem aplicar 30 minutos.
- [ ] Abrir a modal “Editar” pelo lápis: conferir botões “Salvar”/“Cancelar” lado a lado e alinhados à direita na mesma linha do rodapé, estado no topo e ação de ativar/desativar à direita na mesma linha, antes dos campos, inclusive em tela estreita. Alterar somente preço e salvar: o PATCH deve preservar nome, duração, ID e estado. Reabrir, limpar duração e salvar: aplicar 30 minutos.
- [ ] Alterar campos e cancelar: descartar sem gravar e devolver foco à origem ou à lista.
- [ ] Na modal de edição do serviço, abrir “Desativar”: conferir uma segunda modal de confirmação. Cancelar: manter estado e editor aberto com o rascunho. Confirmar depois: preservar o serviço como inativo na lista e no editor; permitir consulta e edição do inativo.
- [ ] Reativar: conferir estado ativo na lista/editor. Pela API, repetir `PUT /services/{service_id}/status` com o mesmo `active`: deve ser idempotente e preservar os demais campos.
- [ ] Conferir paginação pela API com `limit=1` e offsets sucessivos; para validar os controles do painel, preparar mais de 20 serviços fictícios. Ativos e inativos devem continuar listados.
- [ ] Durante operação pendente, conferir bloqueio de outros envios, paginação e atualização da lista. Nenhuma ação deve mostrar contagem fictícia de agendamentos afetados.

### Associar serviços aos profissionais

Pré-condição: proprietário A com trial ativo, profissionais e serviços cadastrados e migration `00010_professional_services.sql` aplicada. O [roteiro operacional](operations.md#validação-local-dos-serviços-do-profissional) detalha os cenários.

- [ ] Em Profissionais, abrir a edição, alterar o nome sem salvar e abrir “Serviços”: conferir modal própria identificando o profissional, preço BRL, duração e estados ativo/inativo e associado/não associado. Novos profissionais e serviços não devem adquirir vínculos automaticamente.
- [ ] Conferir carregamento, vazio, atualização e paginação, incluindo serviços inativos. Pela API, consultar `GET /professionals/{professional_id}/services` com `limit=1` e offsets sucessivos; no painel, usar mais de 20 serviços para conferir que somente a página solicitada é carregada.
- [ ] Associar, remover e reassociar um serviço: cada ação deve enviar um único `PUT /professionals/{professional_id}/services/{service_id}` com `associated` booleano explícito. Somente `200` válido, com serviço e estado correspondentes, confirma sucesso e atualiza o item, sem atualização otimista ou GET adicional obrigatório. Repetir o estado pela API deve ser seguro; remover vínculo ausente não deve criar registro.
- [ ] Pela API, enviar `{"Associated":true}`, `{"ASSOCIATED":false}` e `{"associated":true,"Associated":false}`: esperar `400`, sem alterar o vínculo. Somente a chave exata `associated` é aceita; ausência, `null`, campos extras e valores não booleanos também devem ser recusados.
- [ ] Fechar e reabrir a modal: os vínculos confirmados devem permanecer salvos, e o nome em edição deve continuar como rascunho, sem PATCH. Preço, duração, credenciais e estado dos cadastros não devem mudar.
- [ ] Cadastrar um segundo profissional de A com e-mail fictício exclusivo e configurar conjuntos distintos de serviços: as alterações de um profissional não devem afetar o outro.
- [ ] Desativar e reativar serviço/profissional: preservar os vínculos. Consultar e alterar associações de cadastros inativos deve continuar permitido com escrita ativa, sem ativá-los; a modal deve explicar que inatividade impede novos agendamentos. Agenda e comissões permanecem fora deste fluxo.
- [ ] Durante PUT lento, tentar envio duplicado, ação em outro serviço, paginação, atualização e fechamento por ×, Escape ou “Fechar”: manter controles bloqueados e enviar somente a operação iniciada. Ao terminar, inclusive em falha, liberar os controles.
- [ ] Simular erro de rede, `5xx` e resposta fora do contrato no PUT: mostrar erro seguro, permitir fechar ou tentar novamente e preservar sucessos anteriores. “Tentar novamente” deve repetir o mesmo estado desejado, sem repetição automática, GET de confirmação ou anúncio de rollback. Falha temporária de leitura deve permitir nova tentativa sem declarar logout.
- [ ] Conferir Tab/Shift+Tab, fundo inerte, anúncios de sucesso/erro, temas e tela estreita. ×, Escape e “Fechar” devem atuar somente na modal superior e retornar foco a “Serviços”, preservando o rascunho; fechar o editor deve retornar ao lápis/lista. Confirmação de estado e gestão de serviços não podem abrir juntas. Ao receber `401`, retirar o conteúdo protegido e descartar respostas atrasadas ou da identidade anterior.

## Fluxo 9 — Sessões, logout e recuperação do proprietário

Use duas sessões independentes do proprietário A. Evite sequências de login inválido até concluir este fluxo; rate limiting será validado ao final.

- [ ] Fazer login com A usando variação de caixa no e-mail: deve encontrar a mesma conta. Login com senha errada e conta ausente devem mostrar a mesma recusa genérica.
- [ ] Inspecionar `Set-Cookie`: access `__Secure-barbershop_access` com `Path=/api/v1` e `HttpOnly`; CSRF `__Secure-barbershop_csrf` com `Path=/` e legível para envio no header. Ambos host-only, `Secure`, `SameSite=Strict` e `Max-Age=1296000` (15 dias).
- [ ] Em `/testes`, consultar novamente a sessão e o estabelecimento: não expor senha, token ou e-mail na identidade de diagnóstico. Uso e consultas não devem renovar o prazo da sessão nem chamar endpoint de refresh.
- [ ] Sair em uma sessão: esperar `204`, cookies limpos e redirecionamento a `/login`. A outra sessão independente deve continuar válida.
- [ ] Pelo cliente HTTP, repetir logout com origem e CSRF válidos, mas access ausente ou inválido: continuar retornando `204` e limpando cookies, sem revogar outra sessão não identificada.
- [ ] Voltar a uma rota protegida ou usar o histórico após logout: não recuperar o conteúdo protegido nem uma sessão revogada.
- [ ] Em `/login`, abrir “Esqueci minha senha” e enviar o e-mail confirmado de A: esperar `202` e resposta genérica, encerrando o formulário de solicitação.
- [ ] Em acessos deslogados, repetir com conta ausente, proprietário pendente e profissional: mesma resposta `202`, sem revelar elegibilidade; esses casos não devem receber e-mail de recuperação.
- [ ] Solicitar outro link para A; abrir o anterior: recusar. Abrir o mais recente no Mailpit: `/redefinir-senha` deve remover fragmento e query antes de montar o formulário ou fazer chamadas.
- [ ] Tentar senha inválida e senha igual à vigente: recusar com erro de campo. Definir outra válida: esperar `204`, indicação de sucesso e link de retorno ao login, sem autenticação automática.
- [ ] Na sessão anterior de A mantida no outro perfil, consultar recurso autenticado: esperar `401` e retirada do conteúdo protegido.
- [ ] Entrar com a senha anterior: recusar. Entrar com a nova: aceitar e encaminhar por `/painel` de acordo com a presença do logo.
- [ ] Reabrir o link consumido e acessar confirmação/redefinição sem token: conferir mensagem segura de link inválido, sem valor sensível na tela. Tokens substituídos, usados e inexistentes devem ter a mesma recusa na respectiva API.
- [ ] Conferir expiração do link de recuperação após 1 hora; quando não houver espera manual, registrar essa validação pela suíte de integração do fluxo 14.

## Fluxo 10 — Segundo estabelecimento, papéis e isolamento pela API

Cadastre e confirme B em outro perfil. Preserve IDs fictícios de A e B apenas para estas chamadas locais.

- [ ] Em B ainda sem logo, tentar primeiro upload inválido: conferir recusa definitiva e limpeza de seleção/pré-visualização, sem publicar a página. Depois, enviar logo válido, publicar B e criar um profissional e um serviço exclusivos dele.
- [ ] Como B, conferir configurações, lista de profissionais e catálogo: mostrar somente dados de B. Alternar de conta no mesmo perfil e conferir ausência de dados remanescentes de A.
- [ ] Como B, consultar IDs de profissional e serviço de A: esperar `404`, igual ao caso de UUID válido inexistente, sem revelar dados do recurso.
- [ ] Como B, tentar editar, desativar e reativar o profissional de A e editar ou alterar estado do serviço de A: recusar sem modificar A.
- [ ] Como B, consultar os serviços do profissional de A e tentar associar/remover pares com profissional ou serviço de A: esperar `404`, como para recurso inexistente, sem alterar vínculos. Repetir GET/PUT sem sessão (`401`) e com profissional já tendo trocado a senha (`403`), mantendo origem e CSRF válidos no PUT. Conferir separadamente recusa sem efeito para origem não confiável ou CSRF ausente/inválido.
- [ ] Conferir que consulta/alteração de estabelecimento e upload de logo derivam o tenant da sessão, sem aceitar um identificador enviado pelo cliente para operar A como B.
- [ ] Sem sessão, consultar recursos protegidos: esperar `401`. Com o profissional já tendo trocado a senha, consultar e tentar modificar configurações, profissionais e serviços: esperar `403`.
- [ ] Como proprietário, tentar consultar/editar seu próprio ID pelas rotas de profissionais: não tratar o proprietário como perfil profissional válido.
- [ ] Nas listas de profissionais e serviços, tentar `limit=0`, `limit=101`, `offset=-1`, offset acima de `2147483647` e parâmetros não numéricos: esperar `400` com erro seguro. Conferir padrão `limit=20`, `offset=0` e `has_more` coerente.
- [ ] Em mutação autenticada, omitir ou adulterar `X-CSRF-Token`, preservando o restante válido: esperar `403` sem efeito. Repetir com origem ausente ou fora de `TRUSTED_ORIGINS`; mutações públicas também devem exigir origem confiável.
- [ ] Pela API, tentar PATCH de serviço vazio, nome/preço nulos e campos desconhecidos: recusar. Enviar um campo válido junto de outro inválido: não persistir atualização parcial.
- [ ] Pela API, tentar alterar e-mail, estado ou credenciais pelo PATCH de profissional; tentar alterar slug ou marcador operacional pelo PATCH de configurações: recusar e preservar os valores.
- [ ] Sem sessão, consultar os perfis públicos de A e B: cada slug deve resolver apenas o seu perfil/logo. Slug ausente ou reservado não deve publicar um estabelecimento.
- [ ] Conferir erros com código estável, mensagem em português e `request_id`; validações devem indicar os campos. Não exibir SQL, stack trace, credenciais ou dados de outro estabelecimento.

## Fluxo 11 — Falhas temporárias e concorrência da interface

Execute com A ainda em trial ativo. Restaure cada falha antes do próximo cenário. Use as ferramentas de rede do navegador ou um proxy local para simular falha de rede e respostas `500`/`503`, inclusive depois do recebimento da mutação. A interface apenas exibe erro e libera os controles, sem tentar determinar o resultado da gravação.

- [ ] Simular falha na consulta de `/auth/me`: mostrar erro e nova tentativa, sem afirmar logout em falha de rede ou `5xx`. Restaurar e recuperar a sessão.
- [ ] Simular falha temporária no logout: preservar a identidade exibida, permitir nova tentativa e não afirmar que os cookies foram removidos. Restaurar e confirmar o encerramento com `204`.
- [ ] Simular falha na consulta de configurações ao entrar em `/painel`: mostrar erro e nova tentativa; não redirecionar ao login por indisponibilidade. Restaurar e seguir ao destino correto.
- [ ] Interromper leitura de profissionais/serviços: mostrar erro e tentativa de recarga, com escritas bloqueadas enquanto `can_write` não estiver confirmado. Restaurar e conferir a liberação.
- [ ] Confirmar cadastro de profissional/serviço e falhar somente a recarga posterior da lista: manter sucesso e senha temporária limpa; tentar novamente deve recuperar a leitura, sem repetir o cadastro.
- [ ] Simular erro de rede e `500`/`503` no cadastro de serviço/profissional: exibir erro seguro, preservar campos e liberar nova tentativa explícita, sem GET ou POST automático. Fechar e reabrir não exige conferir a lista.
- [ ] Simular as mesmas falhas na edição: preservar rascunho, manter a lista com dados confirmados e liberar salvar/cancelar/fechar, sem consulta de confirmação. Restaurar a resposta e salvar explicitamente: atualizar lista e editor.
- [ ] Editar nome do serviço/profissional e confirmar mudança de estado: preservar o nome em rascunho e atualizar diretamente os demais campos pelo registro retornado, sem GET adicional. Salvar nome deve enviar somente os campos alterados.
- [ ] Simular erro de rede e `500`/`503` em desativação/reativação de profissional e mudança de estado de serviço: exibir erro, liberar nova tentativa explícita, cancelamento e fechamento por ×/Escape, sem consulta de confirmação nem repetição automática.
- [ ] Na reativação com erro, conservar senha somente em memória para nova tentativa manual. Cancelar/fechar e reabrir: o campo deve voltar vazio; não anunciar reativação ou senha aplicada após falha.
- [ ] Simular `500`/`503` no PATCH de configurações: preservar campos, mostrar erro e liberar edição/upload, sem GET posterior. Confirmar PATCH e falhar apenas sua consulta posterior: manter sucesso, avisar falha de atualização e permitir continuar editando/upload sem repetir o PATCH.
- [ ] Simular erro de rede e `500`/`503` no upload: manter arquivo e pré-visualização, mostrar erro e liberar nova tentativa explícita ou limpeza, sem consulta de configurações. Confirmar upload e falhar apenas sua consulta posterior: manter sucesso e permitir outros envios.
- [ ] Revogar uma sessão em outro perfil durante leitura lenta: ao receber `401`, retirar todo conteúdo protegido. Uma resposta antiga que termine depois não deve restaurá-lo.
- [ ] Alternar rapidamente página/seleção nas listas com rede lenta e depois trocar de conta: respostas antigas não devem substituir a seleção recente nem publicar dados da identidade anterior.
- [ ] Desligar temporariamente o backend, abrir uma página pública conhecida e conferir erro temporário com nova tentativa. Religá-lo e usar “Tentar novamente”: deve buscar novo render no servidor e recuperar o conteúdo, sem tratar falha como estabelecimento inexistente.
- [ ] Em conta fictícia adicional, parar o Mailpit antes do cadastro/reenvio/recuperação elegível: falha de envio após persistência deve preservar o resultado genérico documentado. Religá-lo, solicitar novo link e concluir o fluxo, sem recriar a conta persistida.

Comandos para interromper e restaurar serviços sem remover dados:

```sh
docker compose -f compose.yaml -f compose.dev.yaml stop backend
docker compose -f compose.yaml -f compose.dev.yaml start backend
docker compose -f compose.yaml -f compose.dev.yaml stop mailpit
docker compose -f compose.yaml -f compose.dev.yaml start mailpit
```

Execute somente o par do serviço necessário ao cenário; não pare ambos ao mesmo tempo.

## Fluxo 12 — Trial expirado e preservação dos dados

Deixe este fluxo para depois das escritas de A. Use exclusivamente o estabelecimento fictício descartável A e a preparação SQL abaixo para simular a passagem do tempo; B deve permanecer ativo como controle. Essa preparação altera a janela no banco local e não é uma operação disponível no produto nem uma forma de renovar o trial.

Antes da preparação, em outra aba autenticada de A, abra a edição de um profissional, altere o nome sem salvar e abra “Serviços”. Mantenha essa modal aberta, sem recarregar a aba, para testar a recusa de escrita após a expiração.

Abra o PostgreSQL local com o comando abaixo. `POSTGRES_USER` e `POSTGRES_DB` são lidos dentro do container, sem imprimir seus valores:

```sh
docker compose -f compose.yaml -f compose.dev.yaml exec postgres sh -c 'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

Substitua somente o slug fictício em `target_slug` e execute no `psql`. Antes de confirmar, `UPDATE 1` e o booleano `expired = t` devem indicar uma única fixture; em qualquer outro caso use `ROLLBACK` em vez de `COMMIT`. O procedimento mantém duração de 14 dias e não exclui registros.

```sql
\set target_slug 'validacao-a-rodada-01'
BEGIN;
UPDATE establishment_trials AS trial
SET starts_at = now() - interval '15 days',
    ends_at = now() - interval '1 day'
FROM establishments AS establishment
WHERE establishment.id = trial.establishment_id
  AND establishment.slug = :'target_slug'
RETURNING trial.ends_at <= now() AS expired;
COMMIT;
```

- [ ] Recarregar `/testes` e consultar o estabelecimento: trial deve aparecer expirado; login, consulta de identidade e logout continuam funcionando.
- [ ] Reabrir configurações, profissionais e serviços: todos os dados e o logo permanecem consultáveis, com indicação de modo somente leitura e controles de escrita bloqueados.
- [ ] Na aba mantida com a modal de serviços aberta, tentar alterar um vínculo após a preparação: esperar `403 read_only`, preservar vínculo e rascunho do nome e bloquear os demais formulários da página. Reabrir a modal: consulta e vínculos anteriores permanecem disponíveis, `can_write` deve ser `false` e “Associar”/“Remover” devem ficar desabilitados.
- [ ] Pela API, tentar salvar configurações, substituir logo, cadastrar/editar/desativar/reativar profissional e cadastrar/editar/ativar/desativar serviço: esperar recusa `read_only`, sem qualquer alteração.
- [ ] Deixar uma página aberta antes da expiração e tentar gravar depois: a recusa deve atualizar os direitos de toda a página, bloqueando os demais formulários.
- [ ] Abrir perfil e logo públicos de A sem sessão: permanecer disponíveis e informativos após expiração.
- [ ] Entrar de novo e tentar reutilizar confirmação antiga: não reiniciar o trial. Não esperar tela de assinatura/renovação nesta entrega.
- [ ] Como B, confirmar leitura e escrita normais: a preparação de A não deve afetar outro estabelecimento.

## Fluxo 13 — Navegação, acessibilidade, persistência e proteção contra abuso

- [ ] Percorrer com Tab e Shift+Tab home, cadastro, login, recuperação, configurações, profissionais, serviços, confirmações de ação e `/testes`: conferir rótulos, foco visível, ordem coerente e acionamento por teclado.
- [ ] Conferir `aria-current` no link correto da navegação do painel; a entrada `/painel` não deve marcar Profissionais antecipadamente.
- [ ] Nas duas modais, conferir Tab e Shift+Tab contidos, fundo sem interação, fechamento por `×`/Escape com retorno do foco e rolagem interna em telas baixas; durante envio, `×` e Escape não devem fechar. Clique no fundo não deve descartar o cadastro.
- [ ] Conferir erros associados aos campos, mensagens de carregamento/vazio/erro/sucesso e foco devolvido após cancelamentos; estados desabilitados não devem permitir envio duplicado.
- [ ] Repetir os fluxos visuais nos temas claro e escuro do sistema e em viewport estreito e desktop: sem campos cortados ou ações inacessíveis, com nomes/e-mails longos quebrando adequadamente.
- [ ] Comparar as listas de serviços e profissionais: conferir apresentação comum de nome, detalhes, situação e ações, carregamento, erro, vazio e paginação. Após carregar, ambas devem mostrar a paginação mesmo vazias ou com uma única página, com “Página 1” e os dois botões desabilitados quando não houver outras páginas. Nome/e-mail ou preço/duração e permissões de cada fluxo devem continuar corretos. Em tela estreita, ações ficam abaixo dos detalhes; textos longos não devem provocar rolagem horizontal. Conferir os mesmos estados na referência do design system.
- [ ] Nas duas listas, conferir atualização compacta por ícone de recarga ao lado do título e edição por lápis em cada item. Conferir dicas ao passar o mouse, nomes acessíveis “Atualizar lista”/“Editar [nome]”, foco por teclado, retorno ao lápis após cancelar edição e bloqueios durante operações pendentes.
- [ ] Em todas as modais de cadastro, edição e confirmação e em `/design-system`, conferir ações na mesma linha e à direita, com botões compactos de largura natural, textos curtos e área de toque preservada. Validar temas claro/escuro e telas de 320 px e 375 px, inclusive durante envio. Na reativação, “Confirmar” e “Cancelar” devem compartilhar o rodapé; cancelar não pode submeter. Em todas as modais, “Cancelar” deve usar fundo branco, texto escuro e borda, sem sombra primária, nos dois temas; conferir hover, foco e estado desabilitado.
- [ ] Conferir que o lápis abre uma única modal de edição e que ativar/desativar/reativar não aparecem nas linhas da lista. Iniciar a mudança de estado pela edição: abrir uma segunda modal, com foco no título, botões “Confirmar”/“Cancelar” (“Fechar” após concluir) e Tab restrito à confirmação. Cancelar, × ou Escape devem fechar somente a confirmação, devolver foco à ação de estado e preservar o rascunho do editor. Reativação deve pedir senha temporária na modal de confirmação. Durante envio pendente, × e Escape não podem descartar a operação; após erro, devem permitir fechar. Após sucesso ou cancelamento da confirmação, permitir voltar à edição e devolver o foco ao lápis ao sair.
- [ ] Com uma página cheia de itens em Serviços e Profissionais, conferir rolagem vertical interna e ausência de barra horizontal. Ao rolar os itens, título, atualização e paginação devem manter a posição fora da área rolável. Focar a região por Tab e rolar com o teclado; percorrer as ações até o último item sem perder o indicador de foco. Ao mudar de página ou atualizar, a lista volta ao início. Repetir em tela estreita e no exemplo “Lista longa” do design system.
- [ ] Abrir `/design-system` em desenvolvimento: conferir componentes reais e estados usados no produto. Na verificação de build de produção do fluxo 14, a rota deve resultar em página não encontrada.
- [ ] Executar `make dev-down` e subir novamente com `make dev`, preservando volumes: contas, serviços, profissionais, configurações, trial expirado de A e logos devem permanecer. Conferir logo público também após reiniciar somente o backend.
- [ ] Conferir que somente as portas do Caddy e a UI local do Mailpit estão publicadas; PostgreSQL, SMTP e aplicações internas não devem estar expostos diretamente pelo Compose.
- [ ] Inspecionar os logs locais dos fluxos executados: conferir método, rota parametrizada, status, duração e `request_id`, sem corpos, senhas, tokens, e-mails completos ou caminhos internos de storage.
- [ ] Fazer o teste de limitação de login por último: com conta fictícia, provocar 5 falhas em 15 minutos e tentar novamente; esperar `429` com `Retry-After`. A dimensão de IP pode afetar outros logins locais, portanto aguardar o prazo antes de retomar testes de autenticação.
- [ ] Para cadastro, reenvio de confirmação e recuperação, repetir solicitações fictícias até o limite do respectivo escopo: conferir `429`, `Retry-After` e mensagem segura, inclusive para conta ausente. Não apagar eventos do banco para contornar a proteção.
- [ ] Conferir no navegador que tokens transacionais não ficam em query, path ou `Referer`, que senhas não aparecem nas URLs e que tokens/credenciais não são persistidos em Web Storage. Não exportar HAR ou capturas com conteúdo sensível.

Nunca use `docker compose down -v` neste roteiro: não há backup no escopo inicial e isso remove os volumes persistentes.

## Fluxo 14 — Verificações automatizadas complementares

Estes comandos são verificações a executar no host; este documento não registra que elas já passaram. Instale as versões fixadas e dependências com `make setup`. Docker deve estar acessível ao processo que executa a integração; seu PostgreSQL é descartável e separado do banco local usado acima.

- [ ] Executar `make test-unit`: testes unitários do Go e Vitest devem passar.
- [ ] Executar `make test-integration`: fluxos HTTP reais, migrations e PostgreSQL devem passar, incluindo isolamento, autorização, sessões, tokens de uso único/expiração e recusas de escrita.
- [ ] Na integração de serviços por profissional, conferir unicidade e FKs compostas de tenant, idempotência sem nova versão da linha, preservação da identidade/datas do par e escritas concorrentes no mesmo par e em pares diferentes. A regressão com bloqueio coordenado deve garantir que `updated_at` acompanha a ordem das transições, mesmo quando o comando que aguardou começou antes. A remoção lógica e as transições dos cadastros devem preservar os registros relacionados.
- [ ] Na integração, conferir os cenários já existentes de sessão expirada, trial ausente, bloqueio de fuso após marcador operacional e slug reservado legado preservado sem publicação. Eles exigem fixtures específicas e complementam os caminhos criados pela interface.
- [ ] Na integração, conferir os cenários de concorrência e rollback já existentes: confirmação/reenvio, recuperação concorrente, login versus desativação, troca de senha em andamento versus reativação, reativações concorrentes, associação concorrente de logo, atualização parcial e snapshot consistente de configurações. Esses cenários complementam a validação manual e não exigem introduzir E2E.
- [ ] Executar `make check`: geração e comparação de artefatos, `gofmt`, `go vet -tags=integration ./...`, testes Go e integração, Prettier, ESLint, tipos e Vitest devem passar. O comando já repete as suítes anteriores; pode ser usado como execução consolidada.
- [ ] Executar `make build`: builds de produção do backend e frontend devem concluir.
- [ ] Para conferir o frontend de produção com o ambiente local já ativo, usar o Compose de produção com o estágio `runtime`, mantendo a API em desenvolvimento e o Mailpit local conforme abaixo. Conferir home, login, painel e página pública, e `/design-system` como não encontrada. Ao terminar, restaurar o frontend de desenvolvimento.
- [ ] Registrar falhas e itens não executados com fluxo, passo, resultado esperado/observado e, quando disponível, `request_id`, sem dados sensíveis. Não marcar cenários apenas porque a tela abriu.

Frontend em produção, preservando os demais serviços locais:

```sh
docker compose -f compose.yaml up -d --build --no-deps frontend
```

Restaurar frontend de desenvolvimento após essa conferência:

```sh
docker compose -f compose.yaml -f compose.dev.yaml up -d --build --no-deps frontend
```

## Fluxo 15 — Jornada semanal do profissional

Use um profissional fictício do estabelecimento A com a troca obrigatória de senha ainda pendente e dois perfis de navegador para alternar entre proprietário e profissional. Faça as gravações com o trial ativo e repita a consulta após a expiração simulada no fluxo 12.

- [ ] Em Profissionais, abra a edição, altere o nome sem salvar e abra “Jornada”. Confira os sete dias, o fuso de A e a jornada vazia no primeiro acesso. Adicione dois períodos no mesmo dia, incluindo um com fim às `24:00`, e outro a partir de `00:00` no dia seguinte. Salve e confirme “Jornada salva”. Ao fechar com Escape ou “Cancelar”, confira retorno do foco a “Jornada” e o nome ainda em rascunho, sem alteração na lista. Enquanto A não possuir dados operacionais, confirme que o fuso permanece editável em Configurações após salvar a jornada.
- [ ] Como profissional com troca obrigatória pendente, confira a ausência do link em `/testes` e acesso direto a `/painel/minha-jornada` encaminhado a `/testes`. Repita o acesso direto como visitante (destino `/login`) e proprietário (destino `/painel`). Em nenhum desses acessos a página deve consultar a jornada.
- [ ] Depois de trocar a senha, acesse “Minha jornada” por `/testes`, confira os períodos salvos pelo proprietário e altere um horário. Salve, reabra a jornada como proprietário e confirme a alteração. Remova todos os períodos no outro perfil, salve e confira que a semana vazia persiste nos dois acessos.
- [ ] Tente salvar períodos sobrepostos e um intervalo passando da meia-noite. Confira a mensagem de validação e a preservação da semana gravada. Atrase um salvamento para conferir que não há envio duplicado e que a modal bloqueia seu fechamento e as demais operações do painel até a resposta.
- [ ] Repita os dois acessos em telas estreitas (320 px e 375 px). Percorra início, fim, adicionar, remover e salvar por teclado e toque. Confira alvos de toque, foco visível, campos e ações sem rolagem horizontal e os botões “Salvar” e “Cancelar” alinhados na modal.
- [ ] Com mais de 20 períodos em um dia, altere um horário, troque de página e volte para confirmar o rascunho. Adicione um período e confira o foco em “Início”, inclusive se for criada uma nova página. Tente salvar com um campo inválido em outra página e confira a abertura da página e o foco no campo. Corrija e salve a semana inteira. Após confirmar, confira que “Salvar” fica desabilitado até uma nova edição.
- [ ] Após a expiração simulada do trial, confira a consulta nos dois acessos e o salvamento desabilitado. O proprietário também deve conseguir abrir a jornada de um profissional inativo.

## Fluxo 16 — Seleção de horário na página pública

- [ ] Com um serviço associado a um profissional ativo com jornada, abrir a página pública em 320 px e 375 px. Percorrer serviço, profissional, data e horário com Tab, Shift+Tab e as teclas nativas de cada controle. Conferir foco visível, seleção de horário por teclado e ausência de rolagem horizontal.
- [ ] Escolher um horário e confirmar com nome e telefone fictícios. Conferir resumo e limpeza do formulário. Em outra aba anônima, verificar que o horário confirmado saiu da oferta.
- [ ] Em outra reserva, alterar preço ou duração no painel entre a seleção e o envio. Conferir termos atualizados e confirmar de novo. Se o novo intervalo já estiver ocupado, escolher outro horário com o rascunho preservado.

## Fluxo 17 — Reserva pública e impacto de bloqueios

- [ ] Preparar dois estabelecimentos descartáveis A e B. Em cada um, publicar o perfil, associar um serviço ativo a um profissional ativo e criar uma jornada com vagas. Reservar o mesmo horário em ambos com telefone fictício. Cada perfil deve oferecer somente seu catálogo.
- [ ] Em A, selecionar um horário em duas abas anônimas e confirmar em uma. Na outra, enviar o formulário e verificar o conflito. Escolher outra vaga e confirmar com o rascunho preservado.
- [ ] Em A, selecionar uma vaga e preencher nome e telefone fictícios. Alterar preço ou duração do serviço pelo painel antes de confirmar. Se a vaga ainda comportar o serviço, conferir os termos atualizados, enviar novamente e conferir os valores na confirmação. Repetir aumentando a duração até a vaga deixar de caber e verificar que a página atualiza as vagas, pede outra escolha e conserva nome e telefone.
- [ ] No painel de A, criar um bloqueio sobre uma reserva. A primeira tentativa deve mostrar a contagem. Voltar deve preservar o formulário e devolver o foco. Selecionar “Manter todas”, conferir o bloqueio na lista e verificar a persistência das reservas e a ausência de novas vagas no intervalo.
- [ ] Como profissional de A em Minha jornada, editar um bloqueio para abranger outra reserva. Selecionar “Cancelar todas”, testar a justificativa vazia e enviar uma justificativa fictícia. Conferir intervalo atualizado, auditoria do cancelamento e persistência das reservas de B. Repetir criação e edição com a outra decisão usando reservas fictícias novas.
- [ ] Em A, copiar pelo DevTools o corpo de uma reserva confirmada e cancelá-la por um bloqueio com “Cancelar todas”. Repetir pela API o mesmo POST, com origem confiável, e conferir `409 appointment_not_scheduled` sem nova reserva. Repetir com outro nome e conferir `409 operation_conflict`.
- [ ] Com uma confirmação de impacto aberta, mudar o conjunto de agendamentos em outra sessão. Conferir que o painel pede nova decisão com o impacto atual. Em tela estreita, percorrer a confirmação por teclado e verificar que “Voltar” devolve o foco e preserva o rascunho.
- [ ] Com uma confirmação de edição aberta, alterar o bloqueio em outra sessão e cancelar a última reserva afetada com outro bloqueio. Enviar a confirmação antiga e conferir que o bloqueio mais recente continua gravado. Verificar se o editor mostra o intervalo e o motivo atuais, mantém os campos editados no rascunho e aguarda novo envio.
- [ ] Expirar o trial de A conforme o fluxo 12. Conferir que o perfil de A continua acessível, o catálogo e a criação informam agenda indisponível e B continua agendando.

A contagem e os alertas de desativação de serviços e profissionais ficam para o roteiro da agenda operacional.

## Fluxo 18 — Consulta pública de agendamentos por telefone

Use reservas futuras dos estabelecimentos fictícios A e B preparadas no fluxo 17. Deixe ao menos uma reserva em cada perfil para o mesmo telefone fictício.

- [ ] Em tela estreita, percorrer “Meus agendamentos” com Tab e Shift+Tab. Preencher telefone com DDD e consultar com Enter. Conferir foco visível, serviço, profissional, horário com deslocamento do fuso e ausência de rolagem horizontal.
- [ ] Conferir que o perfil de A lista apenas as reservas de A. Digitar um telefone sem reservas e confirmar que o resultado anterior desaparece antes do novo envio. Conferir a mensagem de lista vazia.
- [ ] Atrasar uma resposta, editar o telefone ou abrir o perfil de B e confirmar que a resposta antiga não repõe os resultados. Voltar pelo histórico e conferir que o campo e a lista foram limpos.
- [ ] Simular falha temporária na consulta e conferir “Tentar novamente”. Em um telefone diferente, atingir a cota de cinco buscas em 15 minutos e conferir a mensagem, sem nova busca automática.
- [ ] Depois de expirar o trial de A conforme o fluxo 12, confirmar que a consulta ainda encontra a reserva futura, enquanto a oferta de novos horários permanece indisponível.

## Fluxo 19 — Cancelamento público de agendamentos

Use uma reserva fictícia futura com antecedência suficiente em um perfil com agenda ativa.

- [ ] Em tela estreita, consulte a reserva em “Meus agendamentos” e abra “Cancelar agendamento” por teclado. Confira serviço, profissional, data, hora e deslocamento GMT. Percorra a modal com Tab e Shift+Tab. Use “Voltar” e confirme que a reserva permanece e o foco retorna ao acionador.
- [ ] Abra novamente e acione “Confirmar”. Verifique que “Agendamento cancelado” aparece, apenas a reserva escolhida sai da lista e o foco volta aos resultados. Consulte o horário original em “Agendar horário” e confira que volta a aparecer quando jornada, bloqueios e limites permitem.
- [ ] Simule uma falha temporária no envio e confira que a reserva continua na lista e a confirmação pode ser repetida explicitamente. A consulta permanece utilizável quando uma agenda expirada recusa o cancelamento.
- [ ] Abra a confirmação de cancelamento em uma aba e reagende a mesma reserva em outra. Confirme o cancelamento na primeira aba e confira que a interface pede nova consulta. Feche a confirmação, consulte novamente pelo telefone e verifique que o novo horário continua reservado.

## Fluxo 20 — Reagendamento público de agendamentos

Use uma reserva fictícia futura e prepare outro serviço com preço e duração diferentes, associado a um profissional com jornada no dia escolhido.

- [ ] Abra “Reagendar” em “Meus agendamentos” e percorra a modal em tela estreita com Tab e Shift+Tab nos temas claro e escuro. Confira o retorno de foco à ação ao voltar, com a reserva original intacta.
- [ ] Escolha o novo serviço, profissional, data e horário. Confira o preço e a duração de destino, o horário local e o deslocamento do fuso antes de confirmar.
- [ ] Confirme e confira o resumo retornado. Consulte o telefone novamente e verifique a nova reserva. Abra “Agendar horário” e confira se o horário anterior volta a ficar disponível quando a jornada e a ocupação permitem.
- [ ] Em outra reserva, simule uma falha de rede na confirmação. Repita explicitamente com os mesmos dados e confira que há uma única troca confirmada. Com duas abas sobre a mesma versão, confirme em uma e confira que a outra pede uma nova consulta.
- [ ] Verifique as mensagens de prazo encerrado, agenda indisponível e conflito de horário sem perder a reserva original.

## Registro da rodada

| Campo                          | Preencher |
| ------------------------------ | --------- |
| Data / responsável             |           |
| Branch / commit validado       |           |
| Navegador / sistema            |           |
| Fluxos concluídos              |           |
| Falhas encontradas             |           |
| Itens não executados e motivo  |           |
| Evidências sem dados sensíveis |           |
