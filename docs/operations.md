# Operação e entrega

## Infraestrutura

- Produção roda em uma única VPS com Docker Compose.
- Serviços permanentes: frontend, backend, PostgreSQL e Caddy. O Compose executa também `logo-storage-init` como tarefa de inicialização de curta duração antes do backend.
- O Compose de desenvolvimento inclui também o Mailpit, preferencialmente por arquivo de override ou profile próprio; ele não faz parte do deploy de produção.
- Exponha a interface web do Mailpit somente no ambiente local e mantenha seu SMTP acessível apenas pela rede interna do Compose.
- Somente Caddy expõe portas HTTP/HTTPS publicamente. Frontend, backend e PostgreSQL permanecem nas redes internas necessárias.
- PostgreSQL e dados operacionais do Caddy usam volumes persistentes.
- Logos enviados pelos estabelecimentos usam um volume persistente local próprio, preservado em deploys e não incorporado às imagens.
- `logo-storage-init` usa root transitoriamente apenas para preparar a raiz do volume como `app:app` com modo `0700`; a API executa como `app` e falha no startup se não conseguir criar e remover um arquivo de verificação em `LOGO_STORAGE_DIR`.
- Adicione health checks. `depends_on` não substitui verificação real de prontidão.
- Considere os recursos da VPS e não introduza serviços gerenciados ou dependências externas sem justificativa e decisão explícita.
- Mantenha o deploy agnóstico ao provedor da VPS. Não dependa de serviços proprietários do fornecedor sem uma decisão arquitetural explícita.
- Ao criar cada componente, selecione a versão estável mais recente disponível naquele momento e fixe-a explicitamente em Dockerfiles, imagens, módulos e lockfiles.
- Não use tags `latest`, intervalos flutuantes ou resolução dinâmica de versão em build e deploy. Atualizações são mudanças deliberadas, revisadas e verificadas antes da release.

### Ambiente local da fundação

- Copie `.env.example` para `.env` e execute `make dev` para subir o ambiente de desenvolvimento. Use `make dev-down` para remover seus containers e redes, incluindo serviços órfãos, sem apagar os volumes persistentes.
- A aplicação é publicada pelo Caddy em `https://localhost:8443`; `http://localhost:8088` apenas redireciona para HTTPS. A interface do Mailpit fica restrita a `http://127.0.0.1:8025`.
- Quando houver migrations de domínio, execute `make migrate-up` para reconstruir a imagem isolada do Goose com os arquivos atuais e aplicá-las após o PostgreSQL ficar saudável.
- Ao atualizar código com o ambiente já ligado, aplique primeiro as migrations pendentes com `make migrate-up` e reconstrua o backend com `docker compose -f compose.yaml -f compose.dev.yaml up -d --build --no-deps backend`. O hot reload do frontend não atualiza o binário Go nem o schema do banco. Depois, recarregue a página ou use a ação de nova tentativa. Não apague volumes para sincronizar o ambiente.
- `compose.yaml` representa a topologia de produção; `compose.dev.yaml` fixa `APP_ENV=development` no backend, usa o estágio de desenvolvimento do frontend com `NODE_ENV=development` e hot reload, acrescenta o Mailpit e sua interface local e fixa o endereço HTTPS de desenvolvimento do Caddy. A imagem de produção do frontend continua usando o estágio `runtime` e o servidor standalone.
- PostgreSQL e SMTP ficam na rede interna de dados. No override local, o Mailpit também participa de uma bridge exclusiva de desenvolvimento para publicar somente sua UI em `127.0.0.1`; a porta SMTP não é publicada. Backend e frontend ficam atrás da rede interna de proxy. Somente o Caddy participa também da rede de borda e publica as portas da aplicação.
- No PostgreSQL 18, monte o volume persistente em `/var/lib/postgresql`; o layout interno versionado é responsabilidade da imagem oficial.
- Use `make compose-config` para validar a composição, `make test-unit` para os testes sem infraestrutura, `make test-integration` para os fluxos do backend contra PostgreSQL descartável e `make test` para ambas as suítes. `make check` também executa geração, formato, análise estática, tipos e todos os testes.
- Os testes de integração exigem Docker acessível ao processo de teste. Testcontainers cria e remove um PostgreSQL `18.6-alpine3.24`, e Goose aplica todas as migrations antes da execução; eles não reutilizam nem alteram o banco de desenvolvimento.
- Antes do primeiro `make dev`, use `make auth-keys` e copie as cinco variáveis produzidas para o `.env`. A saída contém segredos locais e não deve ser versionada nem reutilizada em produção.
- Para confiar no certificado local, copie `/data/caddy/pki/authorities/local/root.crt` do container Caddy para um arquivo temporário e instale-o manualmente no repositório de autoridades do sistema ou navegador. Nunca versione essa CA. Reinicie o navegador depois da instalação.

## Caddy e HTTPS

- Caddy é o único ponto público de entrada e termina HTTPS.
- Encaminhe `/api/v1` ao backend e as demais rotas ao frontend.
- Use HTTPS automático para o domínio único do MVP e persista `/data` do Caddy.
- Preserve cabeçalhos de host, protocolo e cliente necessários, mas confie neles somente quando vierem do proxy controlado.
- A rede `proxy` usa subnet interna fixa e reserva `172.30.0.4` para o Caddy. O backend confia em `X-Forwarded-*` somente quando a conexão direta vem de `172.30.0.4/32`; frontend e outros containers não são proxies confiáveis.
- Uma futura adoção de wildcard/subdomínios exige DNS-01 e é uma mudança separada de infraestrutura.

## Configuração e segredos

- Produção usa `.env` somente na VPS, com permissões restritas.
- Versione `.env.example` com todas as chaves, sem valores sensíveis.
- Ignore arquivos `.env` reais e nunca os copie para imagens ou logs. Os contextos Docker de backend e frontend excluem `.env` e `.env.*`, inclusive em subdiretórios, e preservam somente exemplos `.env.example`. Um teste com o parser de padrões do Docker protege essa exclusão; variáveis reais são fornecidas em runtime.
- Cada aplicação valida configuração obrigatória na inicialização e falha claramente se estiver ausente ou inválida.
- `LOGO_STORAGE_DIR` é um caminho absoluto interno ao container, sem `..` e diferente da raiz do filesystem. No Compose use `/var/lib/barbershop/logos`; não configure um caminho do host nem publique esse diretório pelo Caddy.
- Segredos nunca usam `NEXT_PUBLIC_*`.
- Chaves JWT, credenciais do PostgreSQL e outros segredos ficam somente no backend e na infraestrutura.
- Configure `JWT_ACTIVE_KEY_ID`, `JWT_PRIVATE_KEY_BASE64`, `JWT_PUBLIC_KEYS_JSON`, `CSRF_SIGNING_KEY_BASE64`, `RATE_LIMIT_HMAC_KEY_BASE64`, `TRUSTED_ORIGINS` e `TRUSTED_PROXY_CIDRS`. A chave JWT privada é um seed Ed25519 em base64 sem padding; o keyring público é um objeto JSON de `kid` para chave pública.
- O frontend recebe `API_INTERNAL_URL` (origem HTTP/HTTPS interna da API) e `PUBLIC_APP_URL` (origem HTTPS canônica) em runtime pelo Compose. A inicialização Node valida origens sem credenciais, caminho, query ou fragmento; valores inválidos impedem o startup sem expor seus conteúdos. Essas variáveis são exclusivas ao servidor e não usam `NEXT_PUBLIC_*`.
- O envio SMTP local tem orçamento total de 10 segundos, incluindo DNS e conexão; deadlines menores e cancelamento do chamador interrompem o envio. Falhas de entrega posteriores à persistência mantêm as respostas genéricas documentadas.
- Configure `PUBLIC_APP_URL` como a origem HTTPS usada nos links transacionais e nos metadados da página pública. No ambiente local, `EMAIL_PROVIDER=smtp`, `SMTP_HOST`, `SMTP_PORT` e `SMTP_FROM` apontam exclusivamente para o Mailpit interno. O modo desabilitado é aceito somente em testes; produção recusa a inicialização enquanto não houver um provedor real suportado e explicitamente configurado.
- `PUBLIC_APP_URL` e cada item de `TRUSTED_ORIGINS` devem ser origens HTTPS sem path, query ou fragmento. `SMTP_HOST` não inclui porta; `SMTP_PORT` aceita de 1 a 65535; `SMTP_FROM` precisa ser um endereço válido. `EMAIL_PROVIDER=disabled` é exclusivo de testes.
- Ao adicionar configuração obrigatória, atualize `.env.example` e a documentação operacional.

### Validação local do onboarding pela interface

O [checklist de validação local](local-validation-checklist.md) consolida as
funcionalidades entregues em fluxos sequenciais, incluindo preparação do ambiente,
dados fictícios, resultados esperados, falhas, isolamento e verificações automatizadas.
Os roteiros abaixo detalham os procedimentos por área.

- Com `make dev` em execução e as migrations aplicadas, abra `https://localhost:8443` e siga da home para `/cadastro`.
- Use um e-mail fictício exclusivo, confira as quatro opções brasileiras do seletor de fuso e confirme que um fuso de dispositivo fora da lista usa `America/Sao_Paulo`. Confira a mensagem no Mailpit e abra o link de confirmação no navegador. A página remove o token do endereço antes de chamar a API; a confirmação cria a sessão e leva o proprietário a `/painel`. Sem logo, essa entrada deve encaminhar para Configurações; depois de enviar o logo, novo login ou acesso a `/painel` deve encaminhar para Profissionais. Simule uma falha temporária na consulta de configurações e confirme a mensagem de erro, a nova tentativa e a permanência da sessão.
- No painel, abra “Profissionais”, clique em `+` à direita do título para abrir a modal e cadastre um nome, e-mail fictício exclusivo e senha temporária de teste. A resposta deve aparecer na lista, e o campo da senha deve ser limpo; guarde a senha somente para o login de teste, sem colocá-la em logs, URLs ou capturas públicas. Se o trial estiver expirado, confirme que a lista continua visível e a interface explica o bloqueio de novos cadastros. Saia da sessão do proprietário, entre com o e-mail do profissional e a senha temporária; o login deve abrir `/testes` e exigir a troca da senha antes de liberar recursos de domínio. Confira que a senha temporária não funciona novamente após a troca.
- Como proprietário, abra `/painel/configuracoes`. Confirme que o slug é somente leitura, que o seletor lista apenas “Horário de Brasília”, “Horário da Amazônia”, “Horário do Acre” e “Horário de Fernando de Noronha” e só pode ser alterado quando permitido pela API, e que descrição, endereço, telefone, links e limites opcionais podem ser atualizados ou limpos. O campo de logo aceita PNG, JPEG ou WebP e mostra a pré-visualização no lugar da imagem atual; limpe uma seleção e confira que o campo volta a “Nenhum arquivo selecionado”, sem alterar o logo publicado. Selecione novamente e envie; confirme que a consulta é atualizada e, quando publicável, “Abrir página pública” leva ao slug do estabelecimento. Envie uma segunda imagem e confirme que uma recusa confirmada restaura o logo anterior e limpa o campo; selecione o arquivo novamente para tentar de novo. Em falha de rede ou `5xx`, confira erro, arquivo e pré-visualização preservados e envio liberado para nova tentativa explícita, sem GET de confirmação. Confira mensagens sem detalhes internos. Não há opção para remover o logo publicado. Com trial expirado, confirme que a consulta e o logo atual continuam visíveis e que seleção/envio ficam bloqueados. O telefone aplica máscara para fixo ou celular com DDD, aceita no máximo 10 ou 11 dígitos nacionais e exibe o número persistido sem o código do país. Para redes sociais, confira as seis opções disponíveis, os botões `+` e `×` e o prefixo fixo HTTPS separado do trecho editável. Campos de minutos aceitam zero; o horizonte em dias exige valor positivo; deixar qualquer limite vazio remove a restrição. Após salvar, a tela deve mostrar os valores persistidos; se a consulta posterior falhar, confira o aviso mantendo sucesso, edição e upload disponíveis, sem repetir o PATCH. Links legados incompatíveis com o prefixo do editor devem permanecer intactos ao salvar outros campos; em estabelecimento com slug reservado legado, confirme que há aviso sem alteração automática do endereço.
- No painel, use Tab para percorrer os links “Profissionais”, “Serviços”, “Configurações” e “Área de testes”; Configurações abre `/painel/configuracoes` e o último link abre `/testes`, onde é possível consultar novamente a sessão por `GET /auth/me` e o estabelecimento. Confira que o link da página atual recebe `aria-current`, e que a entrada `/painel` não marca Profissionais como atual. Verifique a navegação em desktop e tela estreita, incluindo acesso direto a `/painel/profissionais` quando o logo estiver ausente. Saia e entre outra vez por `/login`: o proprietário deve voltar a `/painel` e seguir o destino pelo logo. Inspecione os dois cookies e confirme `Secure`, `SameSite=Strict`, `Max-Age` de 15 dias e os caminhos documentados em `docs/architecture.md`; somente o access é `HttpOnly`, e somente o CSRF é legível pelo JavaScript.
- Para recuperação, mantenha uma segunda sessão de teste aberta para verificar a revogação, saia da sessão usada para o fluxo e use “Esqueci minha senha” em `/login` com o e-mail confirmado do proprietário. Abra o link mais recente no Mailpit e confira que `/redefinir-senha` remove fragmento e query antes de mostrar o formulário; defina uma senha diferente da atual, volte ao login e entre com a nova senha. Confira que o link usado não pode ser reutilizado e que a segunda sessão anterior retorna `401`. Não copie token ou senha para logs, URL query ou capturas públicas.
- Para validar a restrição de papel, entre com a conta profissional criada no painel: o login deve abrir `/testes`, exibir a troca obrigatória e não permitir acesso a `/painel/profissionais`. Use somente contas e senhas fictícias e não exponha a senha em comandos ou logs.

### Validação local da gestão de profissionais

- Em Profissionais e Serviços, confira o botão `+` alinhado ao título, modal inicialmente fechada, foco no título ao abrir, Tab restrito à modal e fundo inerte. Teste `×`, Escape, retorno do foco e preservação do rascunho ao reabrir. Durante envio, fechamento fica bloqueado. Após falha, conferir mensagem e controles liberados: fechar, reabrir e tentar novamente não exigem conferência da lista. Confira temas, tela estreita, rolagem interna e descarte do rascunho ao sair do fluxo. O jsdom não valida a contenção nativa do foco nem o layout.

- Com a API atualizada e `make dev` em execução, entre como proprietário e abra `/painel/profissionais`. Confira teclado, foco, temas claro/escuro e tela estreita; a lista e os formulários usam os componentes do design system. Sem confirmação dos direitos da lista, as escritas permanecem bloqueadas; falha de leitura permite tentar novamente.
- Use o lápis “Editar” em profissional ativo ou inativo para abrir a modal de edição. Confira nome persistido, e-mail somente leitura e limites do nome. Salvar sem alterações não envia PATCH; mudar o nome atualiza a lista com a resposta persistida. Cancelar não grava e devolve o foco à origem ou à lista.
- Simule erro de rede e `5xx` ao salvar. O rascunho deve permanecer fora da lista, os controles devem ser liberados e uma nova tentativa depende apenas da ação explícita do usuário, sem GET de confirmação. Durante uma operação pendente, outros envios e mudanças da lista ficam bloqueados. Um `401` remove o conteúdo protegido, inclusive se uma leitura atrasada terminar depois.
- Expire o trial de uma conta fictícia e confira leitura preservada e todas as escritas bloqueadas. Uma recusa `read_only` no cadastro ou na edição deve atualizar o bloqueio da página toda. Se a lista falhar após cadastro confirmado, a confirmação continua visível e o campo de senha permanece limpo.
- Mantenha uma sessão fictícia do profissional aberta em outro navegador. No painel do proprietário, abra a edição pelo lápis e use “Desativar” para abrir uma segunda modal de confirmação. Confira nome, aviso de encerramento das sessões e contagem de agendamentos futuros, inclusive quando for zero. Ao cancelar, confira que o cadastro e as reservas permanecem como estavam. Ao confirmar, lista e editor indicam inativo, o rascunho de nome permanece e as reservas continuam na Agenda. A sessão anterior do profissional deve receber `401`, e novo login deve ser recusado.
- Simule erro na consulta de impacto. Enquanto a contagem não chega, “Confirmar” deve permanecer indisponível. Teste “Tentar novamente” e confira que a região que anuncia o carregamento passa a anunciar a contagem. Simule também erro de rede e `5xx` na gravação da desativação. A modal deve liberar cancelamento, fechamento e nova tentativa explícita da gravação. Confira teclado, foco, temas, `read_only`, recurso ausente e sessão encerrada, com mensagens locais.
- Na modal de edição do inativo, use “Reativar”, confira a identificação e a regra da troca obrigatória, preencha a senha temporária e cancele: reabrir deve apresentar entrada vazia. Confirme a reativação com uma senha válida diferente da anterior e, em outro ciclo de desativação/reativação, com o mesmo valor anterior. Após `200`, lista e editor indicam ativo, a entrada é limpa e o profissional consegue entrar apenas em sessão restrita até concluir a troca obrigatória por uma senha diferente da temporária. Confira a recusa das sessões antigas em ambos os ciclos.
- Simule conflito `professional_already_active`: informar que a tentativa não alterou senha nem sessões, limpar a senha e permitir cancelar sem exigir consulta. Simule erro de rede e `5xx` na reativação: exibir erro, manter senha somente na memória, liberar cancelamento, fechamento e nova tentativa explícita sem GET ou POST automático. Cancelar ou sair deve descartar a entrada. Confira troca de identidade, sessão ausente, modo somente leitura, teclado, temas claro/escuro e tela estreita; nunca coloque a senha em URL, logs, armazenamento persistente ou capturas públicas.
- No editor de profissionais, altere o nome sem salvar e abra “Comissão padrão”. Confira a regra atual, grave 12,50%, um valor fixo e zero. Simule falha temporária e verifique que a entrada permite tentar salvar de novo. Feche, confira o foco e o nome em edição. Com trial expirado, a comissão continua consultável e o formulário bloqueia o envio.

### Validação local da Agenda Operacional

- Em tela estreita, navegue por teclado até “Agenda”, selecione uma data e volte ao dia atual com “Hoje”. Apague parte da data e digite outra: a lista deve manter o dia consultado até a nova data estar completa, e sair do campo com a data incompleta restaura o dia consultado. Como proprietário, filtre por um profissional inativo com registros históricos. Como profissional com senha definitiva, abra a Agenda pela área de sessão e confira apenas os próprios horários.
- Verifique se o dia inicial e os horários seguem o fuso do estabelecimento, incluindo o deslocamento. Com trial expirado, confira o aviso de modo somente leitura e a consulta por data. Expire o trial com a página aberta e tente gravar para conferir o bloqueio; restaure o acesso, use “Atualizar lista” e confira que as ações voltam sem recarregar a página.
- Em “Novo agendamento”, confirme serviço, profissional, data, horário, preço e duração. Simule falha temporária e confira recuperação do rascunho e repetição explícita. Altere os termos no catálogo antes de confirmar e confira a nova confirmação. Verifique o foco ao abrir e fechar a modal e o bloqueio de fechamento durante o envio.
- Use “Reagendar” em uma reserva e mude o serviço. Como proprietário, confira também a troca de profissional. Ao mover para outro dia, confira a confirmação e a saída da lista original. Com a modal aberta, altere a reserva em outra sessão de teste e confirme a opção de atualizar a Agenda diante da versão obsoleta.
- Use “Cancelar” em uma reserva marcada. Confira a identificação do horário, a justificativa obrigatória e a permanência do registro com estado “Cancelado”. Simule falha temporária para conferir nova tentativa com a justificativa preservada.
- Use “Concluir” em uma reserva paga e em uma gratuita a partir do horário de início, como proprietário e como profissional. Confira o valor somente para leitura para o profissional e editável para o proprietário, a forma de pagamento sem opção pré-selecionada e a ausência do campo no atendimento gratuito. Simule falha temporária para conferir nova tentativa com a escolha preservada. Confira na lista o estado “Concluído”, o valor, a forma de pagamento e a comissão, e a transição em “Histórico”.
- Como proprietário, conclua uma reserva com desconto e confira na lista o valor cobrado e o preço da reserva. Use “Corrigir valor” para mudar a forma de pagamento e depois zerar o valor, e confira que a forma de pagamento deixa de ser pedida. Use “Anular” e confira “Registro financeiro anulado” com os valores desconsiderados. Corrija o estado para “Não compareceu” e volte para “Concluído” informando valor e pagamento. Em “Histórico”, confira cada correção, anulação e mudança de estado com a justificativa. Como profissional, confira os mesmos dados sem as ações de correção.
- Use “Registrar atendimento” como profissional, com e sem cliente: confira a hora atual preenchida, a data fixa em hoje, o valor somente para leitura e a posição na lista entre as reservas. Informe uma hora futura e confira a recusa no campo. Como proprietário, registre um atendimento de ontem com desconto, abra a data e confira valor, preço do serviço e comissão. Com a modal aberta e o valor cobrado já editado, altere o preço no catálogo. Confira se o aviso mostra o preço vigente, preserva o valor digitado e pede nova confirmação. Simule falha temporária e confira que a nova tentativa não duplica o registro. Use “Corrigir valor” e “Anular” e confira o retorno do foco, os valores desconsiderados e cada alteração em “Histórico”. Como profissional, confira a ausência das ações de correção.
- Compare “Não compareceu” antes e a partir do horário de início com o relógio do navegador adiantado e atrasado em relação ao servidor. Como proprietário, corrija uma falta ou cancelamento e tente restaurar uma reserva futura com o horário ocupado. Confira as alterações na modal “Histórico” e confirme que ela continua disponível em modo somente leitura.
- Desative um serviço e um profissional em ambiente de teste com reservas futuras. Confira as causas em “Ver alertas”, incluindo uma única linha para a reserva com as duas causas. Use “Abrir dia” para carregar a página da reserva na data e no profissional correspondentes. Confira com uma reserva que apareça depois da primeira página. Reative um dos cadastros ou cancele uma reserva e confira a lista atualizada. Com a modal aberta, alterne para outra janela e volte clicando em “Abrir dia”: o clique deve funcionar na primeira tentativa. Valide alertas em modo somente leitura, foco na lista diária e navegação por teclado em tela estreita nos dois temas.

### Validação local da visão financeira do profissional

- Prepare, como proprietário, no mês atual e para o mesmo profissional: uma reserva concluída, um atendimento sem agendamento com valor cobrado zero, um atendimento anulado e mais de 20 registros, para haver uma segunda página.
- Em tela estreita, entre como profissional e abra “Meus atendimentos” por `/testes`. Confira o período do primeiro dia do mês até hoje, os indicadores e a lista com a reserva concluída, o atendimento gratuito e o registro anulado, que aparece como “Anulado” e fica fora dos totais.
- Informe um fim anterior ao início e um intervalo acima de 366 dias e confira as mensagens no campo sem nova consulta. Navegue entre as páginas do mês atual.
- Como proprietário, corrija o valor de um atendimento e anule mais um na Agenda. Atualize a página do profissional e confira os novos indicadores. Expire o trial e confirme que a consulta continua disponível. Acesse `/painel/meus-atendimentos` como proprietário e confira o encaminhamento para `/painel`, que leva em seguida à área inicial do proprietário.

### Validação local das despesas

- Aplique a migration `00036_expenses.sql` e use a API atualizada. Como proprietário, abra “Despesas” pela navegação do painel. Em “Categorias”, crie uma categoria, repita o nome com outra caixa para conferir a recusa no campo, renomeie, desative e reative.
- Use “Nova despesa” para cadastrar uma prevista e outra com “Já foi paga”. Confira o dia inicial do pagamento, a data prevista que o acompanha até ser editada, as datas recusadas no campo e a lista mostrada depois do cadastro. Cadastre um pagamento anterior ao período consultado e confira o aviso com a data. Simule falha de rede, feche a modal, reabra e repita: deve existir uma única despesa.
- Use “Marcar como paga”, “Desfazer pagamento”, “Editar” e “Cancelar despesa”. Confira a justificativa obrigatória ao desfazer e cancelar, o aviso de que o cancelamento é definitivo, a lista atualizada e o foco após fechar cada modal. Em “Histórico”, confira autor, instante, valores que mudaram e justificativa.
- Desative a categoria de uma despesa e edite a despesa: a categoria aparece como “(inativa)” e pode ser conservada. Com uma modal aberta, altere a mesma despesa em outra aba e confirme a orientação para atualizar a lista.
- Expire o trial e confira que restam as consultas e “Histórico”. Como profissional, confira que `/painel/despesas` não mostra a página e que `GET /api/v1/expenses` responde `403`. Repita a navegação por teclado em tela estreita e nos dois temas.

### Validação local dos serviços do profissional

- Aplique a migration `00010_professional_services.sql` e use a API atualizada, preservando os volumes. Em Profissionais, abra a edição, altere o nome sem salvar e abra “Serviços”. Confira identificação do profissional, preço BRL, duração, estado ativo/inativo e associado/não associado; cadastros inativos continuam consultáveis. Cada ação “Associar” ou “Remover” salva imediatamente apenas aquele vínculo. Faça uma associação, remova e reassocie; feche e reabra para conferir os resultados e confirme que o nome editado não foi salvo.
- Configure conjuntos diferentes para dois profissionais e confira que um não altera o outro. Desative e reative serviço/profissional: os vínculos devem permanecer, e cadastros inativos continuam configuráveis, sem ativação automática. Preço e duração continuam iguais aos do catálogo. Em um serviço associado, use “Comissão” para conferir a padrão, gravar 0% como regra própria e voltar a “Usar comissão padrão”. Confira o retorno de foco e a página atual ao fechar.
- Pela API, envie `{"Associated":true}` ou a chave exata acompanhada de uma variação de caixa: esperar `400` sem alterar o vínculo. A integração protege também a ordem das datas após espera por bloqueio e a ausência de nova versão física em repetições do estado, usando PostgreSQL descartável.
- Durante um PUT lento, confira envio único, bloqueio de outros serviços, atualização, paginação e fechamento por ×, Escape ou “Fechar”. Após erro de rede, `5xx` ou resposta inválida, os controles devem ser liberados; “Tentar novamente” repete o mesmo estado desejado, sem GET ou PUT automático nem anúncio de rollback. Sucessos anteriores permanecem salvos. Confira anúncios de sucesso/erro, recurso ausente e recusa de acesso com mensagens locais seguras.
- Expire o trial depois de abrir a modal e tente alterar um vínculo: `read_only` deve bloquear a modal e os demais formulários da página, preservando consulta e rascunho. Reabra em modo leitura e confira ações de mutação indisponíveis; não confunda falha temporária com sessão ausente.
- Confira carregamento, catálogo vazio, erro temporário e “Tentar novamente”, atualização e paginação sem carregar todas as páginas. Com trial expirado, a consulta permanece disponível. Use duas identidades para conferir descarte do conteúdo anterior; `401` deve retirar o conteúdo protegido e uma resposta atrasada não deve restaurá-lo.
- Confira Tab e Shift+Tab limitados à modal superior, fundo inerte, ×, Escape e “Fechar”, retorno a “Serviços” e preservação do rascunho sem PATCH. Fechar o editor retorna ao lápis/lista. A confirmação de desativação/reativação e a modal de serviços não podem abrir juntas. Verifique temas claro/escuro, tela estreita, rolagem interna da lista e da modal e acesso ao rodapé por teclado. O jsdom não substitui essa conferência nativa.
- Durante o envio da comissão específica, confira que alterações de vínculo, recarga e paginação ficam bloqueadas. Simule falha temporária e tente salvar novamente com o valor preservado. Após expirar o trial, confirme que “Comissão” continua disponível para consulta e que o envio fica bloqueado.

### Validação local do catálogo de serviços

- O catálogo exige a migration `00009_services.sql` aplicada e a API atualizada. Se o botão `+` permanecer desabilitado e a consulta do catálogo falhar, confira essas duas condições antes de investigar direitos de escrita; o frontend bloqueia alterações enquanto não consegue confirmar `can_write`. Após corrigir o ambiente, “Tentar novamente” ou recarregar a página deve liberar os campos para proprietário com acesso ativo.
- Como proprietário, abra “Serviços” em `/painel/servicos` e use `+` à direita do título para abrir o cadastro em modal. Confira carregamento, vazio ou lista paginada com nome, BRL, duração e estado, falha com nova tentativa e `aria-current` na navegação. Confira teclado, temas claro/escuro e tela estreita. Profissionais não acessam a página; com trial expirado, leitura permanece disponível e alterações ficam bloqueadas.
- Cadastre um serviço gratuito e outro com centavos. Confira os limites de nome, preço e duração nos textos de ajuda antes de enviar, nome normalizado, duração vazia como 30 minutos, erros por campo, foco após resposta da API e atualização da primeira página. Uma falha da lista após cadastro confirmado não deve desfazer a mensagem de sucesso.
- Abra “Editar” pelo lápis na lista, confira os valores persistidos na modal, altere somente preço e depois limpe duração para aplicar 30 minutos. Cancelar não grava e devolve o foco. Simule falha de rede, resposta `5xx` e resposta fora do contrato no salvamento: a interface exibe erro, preserva o rascunho e libera fechamento, cancelamento e nova tentativa explícita, sem consulta de confirmação ou repetição automática. Confira que o PATCH envia somente os campos alterados, preservando mudanças concorrentes nos demais campos.
- Dentro da modal de edição, use “Desativar” e confira o nome e a contagem de reservas futuras, incluindo zero. Simule falha da consulta, confirme que o botão continua indisponível e recupere a contagem com “Tentar novamente”. Ao cancelar, confira que o estado e o rascunho são preservados. Teste ×, Escape e Tab na confirmação e o retorno do foco à ação de estado. Ao confirmar, o serviço permanece na lista e no editor como inativo, e as reservas mantêm preço e duração. Reative pelo fluxo existente. Durante a gravação, outros envios, paginação e atualização da lista ficam bloqueados.
- Simule erro de rede e `5xx` na mudança de estado: a interface exibe erro, libera cancelamento, fechamento e nova tentativa explícita sem consulta ou repetição automática. Confira sessão ausente, recurso indisponível e modo somente leitura sem texto bruto do servidor. Ativação e desativação não aparecem nas linhas da lista. Somente envios pendentes bloqueiam fechar a modal por ×, Escape ou cancelar edição. Confira os alertas de desativação na Agenda Operacional.

### Validação local da página pública

- Depois do cadastro, confirmação e envio do logo, abra `/{slug}` sem sessão e confira nome, logo, título e URL canônica no HTML recebido. Verifique descrição, endereço, telefone e redes quando preenchidos; limpe os opcionais no painel e confirme que as seções desaparecem.
- Substitua o logo e recarregue o endereço estável: o navegador deve revalidar a imagem. Estabelecimento incompleto ou slug ausente retorna página não encontrada; uma indisponibilidade da API mostra falha com nova tentativa, sem afirmar inexistência. Depois de restaurar a API, “Tentar novamente” deve solicitar um novo render ao servidor e recuperar a página sem recarregar manualmente o navegador.
- Confira a identificação após expirar o trial, os links por teclado, o foco visível e o layout em tela estreita. Não há controles de disponibilidade nem agendamento nesta entrega. Confira também `/`, `/cadastro`, `/login`, `/painel`, `/testes` e a política existente de `/design-system`.
- Reinicie o backend e confirme que o logo permanece disponível, preservando os volumes. Nunca use `down -v` neste procedimento.

### Validação local da consulta pública de horários

- Execute `cd backend && go test -tags=integration ./integration -run '^TestPublicAvailability'` para verificar a rota anônima com PostgreSQL descartável. Os cenários cobrem o contrato HTTP, fuso e limites locais, bloqueios, agendamentos `scheduled`, elegibilidade, expiração, leitura concorrente e cota por IP, inclusive quando uma vaga abre durante a leitura dos eventos. A suíte também verifica que uma espera pela escrita preserva o instante da decisão e que uma espera pelo lock da chave antecede sua captura.
- A mesma suíte força um plano genérico para as buscas de bloqueios e agendamentos, com dados sintéticos e histórico concentrado em um profissional. A regressão mede quantas linhas cada busca lê em relação ao número de horários candidatos.
- A página pública permite consultar horários após selecionar serviço, profissional e data. A rota `GET /api/v1/public/establishments/{slug}/availability` também aceita consulta direta com os UUIDs de serviço e profissional associados e uma data civil em `YYYY-MM-DD`.
- Cada instância da API processa simultaneamente até metade das conexões configuradas no pool PostgreSQL para esta rota, com mínimo de uma consulta. A fila comporta até o mesmo número de consultas em espera, antes da reserva de cota. Fila cheia ou prazo total de cinco segundos esgotado resulta em `503 availability_busy`. O prazo inclui fila, reserva da cota e leitura no PostgreSQL.

### Validação local do onboarding pela API

- Suba o ambiente com `make dev`, aplique as migrations com `make migrate-up` e acesse o Mailpit em `http://127.0.0.1:8025`.
- Cadastre um owner por `POST /api/v1/auth/register`; a resposta esperada é `202` e a mensagem deve aparecer no Mailpit. Falha de SMTP depois da persistência não desfaz o cadastro.
- Solicite uma substituição por `POST /api/v1/auth/email-confirmation`; a resposta permanece `202` para conta inexistente, já confirmada ou elegível. Para uma conta elegível, use somente a mensagem mais recente, pois o token anterior foi invalidado.
- Copie manualmente apenas o valor de `token` do fragmento de `/confirmar-email#token=...` e envie-o no corpo de `POST /api/v1/auth/email-confirmation/verify`. Nunca coloque o token em path ou query. A resposta `200` cria a sessão e o trial.
- Preserve os cookies retornados e consulte `GET /api/v1/establishment`; a resposta deve conter o mesmo tenant, o fuso persistido e o trial ativo com limites UTC separados por exatamente 14 dias.
- Depois de enviar um logo válido como owner, consulte `GET /api/v1/public/establishments/{slug}/logo` sem cookies. Confira os bytes e `Content-Type`, `Content-Length`, `X-Content-Type-Options: nosniff`, `Cache-Control: public, no-cache` e `ETag`. Repita com `If-None-Match` igual ao ETag e confirme `304` sem corpo; substitua o logo e reutilize o ETag antigo para receber `200` com os novos bytes. Confirme que slug reservado, slug ausente e estabelecimento sem logo retornam `404`, e que a leitura continua disponível após expirar o trial.
- Use identificadores fictícios e descarte cookie jar e token ao terminar. Os comandos completos estão no `README.md`.

## CI/CD e releases

- GitHub Actions executa verificações e inicia deploy por SSH na VPS.
- Produção é acionada somente pela publicação de uma GitHub Release estável.
- Use SemVer em tags `vMAJOR.MINOR.PATCH`; não mantenha fluxo de deploy para drafts ou pre-releases.
- O deploy usa exatamente o commit referenciado pela tag.
- Antes do SSH, execute geração, testes, lint, formato, tipos e builds aplicáveis; qualquer falha impede o deploy.
- Host, usuário, chave SSH e credenciais ficam em GitHub Actions Secrets e não aparecem em logs.
- Use um usuário de deploy com permissões mínimas.
- A VPS recebe o código, faz checkout explícito do commit e constrói as imagens localmente com Docker Compose.
- Não use registry no fluxo inicial. Adoção futura de GHCR ou equivalente é uma mudança de processo.
- Valide a configuração Compose antes de substituir containers e registre apenas o hash do commit implantado.
- Preserve volumes do PostgreSQL e Caddy e evite comandos destrutivos.

### Migrations no deploy

- Com PostgreSQL saudável, execute `goose up` como tarefa isolada antes de atualizar o backend.
- Falha de migration interrompe o deploy e mantém a versão anterior em execução.
- Migrations precisam ser compatíveis com a versão ainda ativa durante a atualização.
- Para mudanças destrutivas, use etapas expansivas e contrativas em releases separadas.
- A migration `00002_owner_onboarding.sql` exige que `establishments` esteja vazia, pois os registros mínimos anteriores não possuem nome, slug ou fuso que possam ser preenchidos sem inventar dados. Se a precondição falhar, interrompa o deploy e trate explicitamente os registros antes de reaplicar; não os apague nem atribua valores fictícios.
- A migration `00003_access_only_sessions.sql` remove `refresh_tokens` e seus hashes. A aplicação existe somente em ambiente local nesta mudança; pare o backend antigo antes de aplicar a migration. O `Down` recria a tabela vazia e não recupera os hashes descartados. Antes de qualquer release em produção, reavalie a estratégia de migração e a ausência de backup.
- A migration `00006_establishment_settings.sql` preserva os estabelecimentos existentes e cria os novos campos como opcionais. Seu `Down` recusa rollback enquanto houver dados de configuração, para evitar apagá-los silenciosamente.
- A migration `00007_establishment_operational_lock.sql` preserva estabelecimentos existentes e inicia o marcador como nulo. Seu `Down` recusa rollback enquanto houver marcador, para não reabilitar alteração de fuso após a criação de dados operacionais.
- A migration `00008_establishment_logos.sql` preserva estabelecimentos existentes e inicia `logo_id` como nulo. Seu `Down` recusa rollback quando existe metadado de logo, pois o volume local não possui backup no escopo inicial e apagar as referências do banco poderia deixar arquivos órfãos.
- A migration `00011_professional_weekly_schedule.sql` preserva os cadastros e vínculos existentes e começa com jornadas vazias. Seu `Down` recusa rollback enquanto houver períodos gravados para preservar as jornadas configuradas.
- A migration `00012_professional_schedule_blocks.sql` acrescenta tabelas inicialmente vazias para bloqueios e revisões. Seu `Down` bloqueia as duas tabelas durante a verificação e recusa rollback enquanto houver bloqueios ou revisões gravados, inclusive de bloqueios cancelados.
- A migration `00013_schedule_blocks_upcoming_by_end.sql` acrescenta um índice parcial. O PostgreSQL permite leituras e serializa escritas na tabela de bloqueios enquanto constrói o índice. O rollback remove apenas o índice novo.
- A migration `00014_schedule_blocks_history_indexes.sql` troca dois índices em uma transação e preserva bloqueios e revisões. A construção e a remoção de índices adquirem bloqueios na tabela. Em bases grandes, reserve uma janela para a troca. O rollback restaura os dois índices anteriores.
- A migration `00015_schedule_blocks_ongoing_index.sql` cria um índice parcial GiST para intervalos vigentes. A extensão `btree_gist` acompanha a imagem PostgreSQL usada pelo projeto. Se ainda precisar ser instalada, o usuário da migration precisa de permissão `CREATE` no banco. A construção do índice permite leituras e bloqueia escritas na tabela até o commit. O rollback remove apenas o índice.
- A migration `00016_clients.sql` acrescenta uma tabela de clientes inicialmente vazia. O rollback bloqueia a tabela e recusa a reversão enquanto houver cadastros.
- A migration `00017_appointments.sql` acrescenta uma tabela de agendamentos inicialmente vazia e reutiliza a extensão `btree_gist` para a exclusão de sobreposições. O rollback bloqueia a tabela e recusa a reversão enquanto houver agendamentos em qualquer estado.
- A migration `00018_appointment_creation_operations.sql` acrescenta o registro de operações usadas para recuperar confirmações públicas. O rollback bloqueia a tabela e preserva operações confirmadas ao recusar a reversão quando houver chaves gravadas.
- A migration `00019_appointment_state_changes.sql` acrescenta o histórico de cancelamentos por bloqueio. Seu rollback bloqueia a tabela e recusa a reversão enquanto houver histórico.
- A migration `00023_public_appointment_cancellation_history.sql` adiciona a autoria do cliente ao histórico. A alteração de restrições e a criação do índice usam bloqueio da tabela. A reversão adquire bloqueio exclusivo e recusa a operação quando há histórico de cancelamento público.
- A migration `00024_appointment_reschedule_revisions.sql` preserva dados e históricos existentes. A alteração de `appointments` e a criação da chave composta bloqueiam a tabela durante a migration. O rollback bloqueia agendamentos e revisões e recusa a reversão se existir histórico de reagendamento.
- A migration `00025_operational_agenda_index.sql` cria o índice da agenda diária em `appointments`. A construção permite leituras e adia escritas na tabela. A reversão remove apenas o índice.
- A migration `00026_appointment_rescheduling_staff_actor.sql` acrescenta a referência de autoria interna em `appointment_reschedule_revisions` e preserva as revisões públicas. A alteração usa bloqueio da tabela. A reversão recusa a remoção quando houver revisões de membros da equipe.
- A migration `00027_appointment_staff_state_changes.sql` acrescenta versões ao histórico de alterações internas de estado e preserva os registros do cliente e dos bloqueios. A alteração usa bloqueio da tabela. A reversão é recusada quando houver transições internas gravadas.
- A migration `00028_public_cancellation_schedule_version.sql` preenche a versão de cancelamentos públicos existentes pela versão da reserva antes de habilitar correções pelo proprietário. Atualiza as linhas públicas e o índice de consulta sob bloqueio da tabela. Um gatilho preenche a versão nas gravações do backend anterior durante a troca dos containers. A reversão é recusada se houver correções de estado, pois a versão permite distinguir cancelamentos públicos anteriores de um cancelamento vigente.
- A migration `00030_commission_configuration.sql` acrescenta as colunas de comissão com 0% nos perfis e herança nos vínculos. A alteração bloqueia as duas tabelas. A reversão recusa descartar comissões padrão diferentes de 0% ou qualquer regra específica, inclusive de vínculos removidos.
- A migration `00031_service_records.sql` acrescenta a tabela de registros financeiros dos atendimentos, inicialmente vazia, e passa a aceitar conclusões no histórico de estados, sem alterar os registros existentes. As chaves estrangeiras adiam escritas em agendamentos, profissionais, serviços e usuários até o commit, e a troca da restrição bloqueia o histórico de estados. A reversão bloqueia as tabelas envolvidas e é recusada enquanto houver registros financeiros ou conclusões no histórico.
- A migration `00032_service_record_corrections.sql` mantém os registros financeiros existentes como válidos, acrescenta os dados de anulação e cria a tabela de correções, inicialmente vazia. A troca de restrições e índices bloqueia `service_records` e o histórico de estados até o commit. A reversão bloqueia as tabelas envolvidas e é recusada enquanto houver correções, anulações ou mudanças de estado que retirem ou recuperem uma conclusão.
- A migration `00033_service_record_void_versions.sql` bloqueia `service_records` enquanto acrescenta a versão da anulação e seu índice. Registros existentes conservam os dados e têm versão de anulação nula. O backend anterior pode continuar gravando anulações sem a versão durante a troca dos containers. A reversão é recusada enquanto houver anulações com versão.
- A migration `00034_walk_in_service_records.sql` mantém os registros financeiros e as correções existentes e passa a aceitar registros sem agendamento. A alteração bloqueia `service_records` e `service_record_corrections` até o commit, e a nova chave estrangeira adia escritas em clientes. O backend anterior pode continuar concluindo, corrigindo e anulando atendimentos durante a troca dos containers. A reversão bloqueia as tabelas envolvidas e é recusada enquanto houver atendimentos sem agendamento, suas correções ou operações.
- A migration `00035_service_records_recognition_indexes.sql` cria dois índices em `service_records`. A construção permite leituras e adia escritas na tabela até o commit. A reversão remove apenas os índices.
- A migration `00036_expenses.sql` acrescenta as tabelas de despesas, inicialmente vazias, e cadastra as nove categorias padrão. As chaves estrangeiras adiam escritas em estabelecimentos e usuários até o commit. O backend anterior não usa essas tabelas e continua funcionando durante a troca dos containers. A reversão bloqueia as tabelas e é recusada enquanto houver despesas ou categorias personalizadas.
- A migration `00029_appointment_state_history_index.sql` indexa mudanças de estado por estabelecimento e agendamento. A construção permite leituras e adia escritas na tabela até o commit. A reversão remove apenas o índice.
- A migration `00020_schedule_block_edit_confirmations.sql` preserva os bloqueios e revisões existentes e inicializa cada versão a partir das revisões gravadas. O rollback recusa remover os dados de confirmações de edição já aplicadas.
- A migration `00022_appointment_lookup_index.sql` acrescenta um índice parcial dos agendamentos `scheduled`. A construção permite leituras e adia escritas na tabela de agendamentos. O rollback remove apenas o índice.

### Diagnóstico de slugs legados em conflito

Antes de habilitar a resolução ou publicação de páginas públicas, execute a consulta somente de leitura abaixo no PostgreSQL para identificar slugs legados que coincidem com rotas da plataforma:

```sql
SELECT slug
FROM establishments
WHERE slug = ANY (ARRAY[
    'admin', 'api', 'assets', 'cadastro', 'confirmar-email',
    'design-system', 'login', 'painel', 'recuperar-senha',
    'redefinir-senha', 'testes'
]::text[])
ORDER BY slug;
```

A consulta retorna somente os slugs conflitantes. Não registre seus resultados em logs ou tickets nem altere os cadastros automaticamente. Preserve os slugs existentes e exija resolução operacional explícita antes de qualquer mudança ou publicação.

## Persistência

- Não existe rotina de backup do PostgreSQL no escopo inicial.
- Não introduza backup externo ou sua automação sem nova decisão.
- Preserve o volume em deploys e manutenções.
- A ausência de backup também se aplica ao volume de logos no escopo inicial.
- Antes de alteração destrutiva, destaque a ausência de backup e prefira alternativa reversível.
- Preserve `logos_data` em `docker compose down` e deploys; não use `down -v` em ambientes com dados. A tarefa `logo-storage-init` ajusta apenas a raiz do volume e o backend permanece sem privilégios de root. Se o backend não iniciar, confira o estado de saída de `logo-storage-init` e os logs do container, corrija a configuração ou as permissões e recrie os serviços sem apagar o volume.
- Para investigar resíduos, pare primeiro o backend e liste os nomes no volume. Compare cada chave com os logos atualmente associados por `establishments.logo_id` e `establishment_logos.id`; metadados de logos substituídos permanecem no banco sem representar um objeto atual. Remova manualmente somente arquivos sem associação atual, após confirmar também a origem do resíduo; não faça limpeza recursiva nem automatize exclusões. Temporários `.write-*` só podem ser removidos após confirmar que o backend está parado e que são resíduos de uma interrupção.
- Se `PUT /api/v1/establishment/logo` falhar, a associação anterior é preservada quando o erro é confirmado. Eventos `establishment_logo_association_uncertain` exigem consultar o `object_key` atual em `establishments`/`establishment_logos` antes de remover qualquer objeto; não apague o novo objeto enquanto o estado do commit não estiver confirmado. Eventos `establishment_logo_upload_compensation_failed` e `establishment_logo_cleanup_failed` indicam possíveis objetos órfãos: aplique o procedimento de comparação com metadados acima e remova manualmente somente objetos sem referência. Esses eventos não registram conteúdo, nome enviado, caminho nem chave.
- Para uma futura troca para S3, copie somente os logos atualmente associados, preservando suas chaves e comparando tamanho e SHA-256 com os metadados alcançados por `establishments.logo_id`, antes de apontar a aplicação ao novo adaptador. Mantenha os originais locais até validar leituras no novo storage; sua remoção exige uma decisão operacional posterior, pois não há backup.

### Manutenção dos dados de autenticação

- Ainda não existe tarefa agendada para retenção de `auth_sessions`, `email_confirmations`, `password_recovery_tokens` ou `auth_login_attempts`; os fluxos atuais já gravam nessas tabelas, que poderão crescer sem limite. A emissão e o consumo de tokens de recuperação já estão entregues na API. Implemente e valide a manutenção antes de operar autenticação continuamente em produção.
- A consulta pública de disponibilidade grava um evento em `auth_login_attempts` por consulta admitida, inclusive aquelas que retornam `404` ou `403`. O limite de 60 por minuto permite até 86.400 eventos por IP ao dia. A rotina de retenção de eventos permanece pendente e deve estar operante antes do uso contínuo da rota em produção.
- A criação pública grava na mesma tabela um evento por tentativa admitida sob o escopo `public-appointment-creation`, inclusive replays e recusas de domínio. A cota de 10 por minuto equivale a até 14.400 eventos por IP ao dia. A mesma chave HMAC configurada para rate limiting também deriva, com domínio separado, o resumo persistido das operações. Trocar a chave impede a comparação dos replays já confirmados com o resumo anterior.
- A consulta pública de agendamentos grava dois eventos por busca admitida em `auth_login_attempts` sob o escopo `public-appointment-lookup`: um por IP e um por telefone normalizado no estabelecimento. Com até 60 buscas por hora por IP, são até 2.880 eventos por IP ao dia, incluindo páginas subsequentes e resultados vazios. A migration `00021_appointment_lookup_quota.sql` habilita a dimensão de telefone nesse escopo. A validação da restrição examina os eventos existentes sob bloqueio exclusivo da tabela e pode interromper temporariamente autenticação e rotas com cotas. Sua reversão exige que esses eventos já tenham expirado e sido removidos pela retenção. A rotina planejada inclui esse escopo.
- Inclua `public-appointment-cancellation` na retenção de `auth_login_attempts`. O escopo grava um evento por tentativa admitida, inclusive repetições e recusas de domínio. O limite de 60 por hora equivale a até 1.440 eventos por IP ao dia.
- Inclua também `public-appointment-rescheduling` e `public-appointment-rescheduling-availability`. O primeiro grava um evento por leitura de opções ou confirmação admitida, até 1.440 por IP ao dia. O segundo grava um evento por consulta de horários admitida, e o limite de 60 por minuto permite até 86.400 eventos por IP ao dia.
- Execute a manutenção ao menos diariamente como comando idempotente e observável, invocado pelo ambiente da VPS sem criar um novo serviço permanente. Proteja execuções concorrentes e processe exclusões em lotes para limitar bloqueios, WAL e picos de I/O.
- Antes de habilitar exclusões, registre apenas contagens agregadas dos candidatos, valide as janelas definidas na arquitetura e confirme a ordem exigida pelas chaves estrangeiras. Nunca registre hashes, tokens, IPs, e-mails ou identificadores individuais.
- Acompanhe por tabela a contagem aproximada, o tamanho total e a idade do registro elegível mais antigo. Confirmações e tokens de recuperação só podem ser removidos depois de consumidos, invalidados ou expirados e da margem operacional definida. Emita alerta quando a rotina falhar ou quando a idade ultrapassar a janela esperada; não dependa apenas do tamanho atual do volume.
- Deixe o autovacuum recuperar o espaço para reutilização normal. `VACUUM FULL` exige bloqueio e reescrita da tabela e só pode ser uma intervenção excepcional planejada.

## Logs e desempenho

- Use somente logs dos containers via Docker Compose; não adicione plataforma externa no MVP.
- Configure rotação para todos os containers com `max-size: 10m` e `max-file: 5`, evitando crescimento ilimitado no disco da VPS.
- Aplicações e Caddy escrevem em `stdout`/`stderr`; não mantenha arquivos de log próprios dentro dos containers. O Caddy remove as queries das URIs e omite `Referer` de requisições e `Location` de respostas nos logs de acesso e erro, inclusive quando o backend recusa a solicitação ou está indisponível.
- Backend escreve JSON estruturado em `stdout`/`stderr` em produção.
- Gere ou propague `request_id` em todo o fluxo.
- Para cada requisição, registre método, rota parametrizada, status, duração total e `request_id`.
- Cronometre etapas relevantes com nomes estáveis, incluindo tempo acumulado e quantidade de consultas PostgreSQL.
- Quando útil, separe validação, disponibilidade e cálculos financeiros.
- Use relógio monotônico e milissegundos de forma consistente.
- Evite dupla contagem e indique se tempo de aplicação inclui ou exclui banco.
- Não registre corpos completos, senhas, JWTs, telefones, parâmetros SQL, dados pessoais ou segredos.
- Use rota parametrizada, nunca URL concreta, para evitar cardinalidade e vazamentos.
- Logs de acesso do Caddy não contêm dados sensíveis; telefones e segredos nunca vão em URL ou query string.

## Testes e qualidade

- O backend combina testes unitários com `testing` e testes de integração sob a build tag `integration`; o frontend usa testes unitários com Vitest.
- Regras devem continuar testáveis sem rede, HTTP ou banco reais. A integração complementa essa cobertura nos contratos entre roteamento, middleware, serviços, persistência, migrations e PostgreSQL.
- A suíte de integração usa Testcontainers e exige Docker. Ela sobe um banco descartável por execução, aplica as migrations reais e usa servidor HTTP TLS local; falha se essa infraestrutura não puder ser provisionada.
- Não adicione E2E nem integração de frontend sem decisão nova.
- Testes unitários verificam comportamentos observáveis e regras de negócio, cobrindo fluxos, recusas e invariantes relevantes. Evite acoplá-los a detalhes internos, casos sem risco ou requisito identificável e comportamento de bibliotecas.
- Testes de integração verificam as jornadas reais entregues e priorizam autenticação, autorização, isolamento de tenant, transações e constraints; amplie-os quando novos fluxos persistidos forem implementados.
- Correções incluem teste de regressão no nível mais baixo capaz de reproduzir o defeito com fidelidade.
- Backend: `gofmt`, testes unitários, testes de integração e `go vet -tags=integration ./...`.
- Frontend: testes unitários, ESLint, Prettier e checagem de tipos.
- Verifique builds quando a mudança afetar compilação ou empacotamento.

## Git e pull requests

- Não há formato obrigatório ou Conventional Commits.
- A skill [barbershop-task-planner](../.agents/skills/barbershop-task-planner/SKILL.md) avalia possíveis refatorações nos fluxos e módulos afetados pelo planejamento. Refatorações necessárias entram nas subtarefas com justificativa e verificação da preservação de comportamento e contratos; melhorias opcionais são registradas separadamente, sem ampliar automaticamente a entrega.
- A skill [barbershop-plan-implementer](../.agents/skills/barbershop-plan-implementer/SKILL.md) executa o plano autorizado por completo em branch dedicada, com verificações, revisão independente por IA e um commit por tarefa. O avanço entre tarefas não depende de revisão ou aprovação manual do usuário; decisões pendentes e bloqueios reais continuam exigindo intervenção. Push e merge exigem solicitação explícita.
- A skill [barbershop-code-review](../.agents/skills/barbershop-code-review/SKILL.md) pode ser usada diretamente e é exigida pelo implementador de planos na revisão independente por IA. Prioriza investigar bugs, lógica, concorrência, contratos e performance antes de organizar o relatório; relaciona invariantes relevantes a cenários concretos de falha e às assertions reais dos testes. Hipóteses plausíveis são confirmadas, refutadas por proteções concretas ou registradas como limitações, sem tratar uma suíte verde como cobertura de propriedades não verificadas.
- A revisão também avalia arquitetura, segurança, padrões, duplicação, legibilidade e refatorações. Depois da investigação funcional, compara mecanismos equivalentes, variantes e consumidores e responsabilidades acumuladas. A entrega separa correções de melhorias opcionais, com evidências e contratos a preservar; resume riscos investigados, verificações e limites, sem quantidade mínima de achados ou tabela de cobertura obrigatória.
- Na revisão por IA, a validação no navegador pelo revisor é opcional, inclusive no gate do implementador de planos. A revisão do frontend usa código, testes e evidências disponíveis e registra comportamentos relevantes que ficaram sem confirmação.
- O pedido de revisão por IA exige a leitura do `AGENTS.md`, das instruções locais, dos documentos obrigatórios e das skills pertinentes ao escopo. O revisor não implementa correções, altera os fontes revisados ou cria commits; pode criar sondagens temporárias em `/tmp` ou numa cópia isolada e usar infraestrutura descartável, preservando o checkout e os dados de desenvolvimento e produção. Registra as referências consultadas e as lacunas que impeçam concluir a revisão.
- O gate obrigatório de pull request executa os testes unitários aplicáveis e os testes de integração do backend.
- Lint, formato, tipos, geração e builds continuam parte da validação e do pipeline de release.
- Commits devem ser focados e não misturar alterações não relacionadas.
