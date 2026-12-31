# Notas de versão

## 2.0.1 — 2026-12-31

A biblioteca e as conversas longas abrem mais rápido. Corrigimos problemas na sincronização, na restauração de jogos salvos e na transferência de jogos.

### Alterado

- Bibliotecas grandes abrem mais rápido e a rolagem ficou mais fluida na lista e na grade.
- O launcher libera mais memória quando minimizado ou durante o jogo.
- Os cartões aparecem em grupos. Novas descrições são salvas separadamente do catálogo principal.
- Atualizar fontes grandes consome menos memória e exige menos gravações em disco.
- O cálculo do espaço em disco ficou mais rápido e salva os tamanhos dos jogos de uma vez.
- No Big Picture, as fileiras e a grade da biblioteca abrem mais rápido. A navegação com o controle responde melhor.
- Conversas longas abrem mais rápido. Novas mensagens não tiram você do trecho do histórico que está lendo.
- A lista de arquivos nos detalhes do download abre mais rápido mesmo com milhares de itens.
- As conquistas recentes carregam apenas os ícones necessários.
- O launcher acessa menos o disco ao atualizar muitas capas de uma vez.
- A sincronização restaura vários jogos na biblioteca mais rápido.

### Corrigido

- Cada conta tem sua própria biblioteca e histórico de conquistas. Se você sincronizava várias contas neste dispositivo, a biblioteca compartilhada continua disponível no modo visitante. Ative a sincronização na sua conta para restaurar os jogos da nuvem.
- A sincronização preserva ajustes independentes em cada dispositivo e o tempo jogado durante o processo.
- Jogos adicionados de novo permanecem na biblioteca ao reiniciar, mesmo se os relógios divergirem.
- Se a conexão cair, o primeiro envio da biblioteca continua sem perder o tempo de jogo já enviado.
- A sincronização na nuvem detecta alterações nos jogos salvos mesmo quando o tamanho e a data de modificação do arquivo não mudam.
- A restauração confere de novo os dados locais. Uma nova tentativa mantém o backup original.
- Uma exclusão interrompida não faz mais o launcher reenviar os dados à nuvem.
- Se o novo arquivo contiver nomes inválidos, o backup atual na nuvem será preservado.
- Depois de reiniciar, a fila mantém os downloads pausados e respeita os que foram iniciados manualmente.
- Ao reconectar, o launcher verifica e reutiliza as partes já baixadas.
- Pausar o download ou perder a conexão cancela os pedidos pendentes de partes dos arquivos.
- Remover um download com vários arquivos preserva os arquivos fora da pasta dele.
- Ao mover um jogo, os arquivos alterados na pasta de origem durante a cópia são preservados.
- Uma atualização de jogo pausada não é mais considerada travada.
- Ao recuperar uma atualização interrompida de um jogo, o launcher verifica para qual versão é possível voltar.
- Se a atualização do launcher for interrompida, a recuperação preserva a última cópia funcional.
- Tentar instalar de novo não inicia mais um segundo instalador para o mesmo download.
- Cancelar a busca por jogos instalados interrompe a importação.
- Cliques repetidos na página de um jogo não duplicam os comandos de iniciar ou parar.
- A sessão de um jogo emulado termina quando o launcher confirma que o emulador foi fechado.
- No Mac, remover um jogo de uma subpasta não afeta mais a garrafa do CrossOver de outro jogo.
- A busca considera nomes alternativos do mesmo jogo ao contar as fontes e escolher a versão.
- Se uma fonte remover um lançamento, a lista passa a usar outra fonte sem repetir o aviso.
- Se uma edição anterior não for salva, o texto mais recente da anotação é preservado.
- O chat volta a receber mensagens quando a conexão para de transmitir dados.
- Alterar a visibilidade de um jogo durante a sessão agora atualiza seu status.
- Ao repetir uma sincronização, as conquistas desbloqueadas nesse intervalo são preservadas.
- Comandos pendentes de outros dispositivos permanecem na conta de origem.
- Mais 101 melhorias, incluindo 82 pequenas correções e 19 otimizações de desempenho.

## 2.0.0 — 2026-12-23

O Typhon 2.0 traz uma interface totalmente renovada. Clique na capa de um jogo recente para voltar a jogar, gerencie os dados salvos na página do jogo e acompanhe a fila e a velocidade dos downloads.

### Adicionado
- Escolha Português (Brasil) nas configurações do launcher ou do Big Picture. O teclado na tela inclui ç e letras com acentos
- Clique nas capas no topo da biblioteca para abrir jogos recentes. Veja os demais em grade ou lista e ajuste o tamanho e o espaçamento das capas
- A aba Dados salvos mostra os backups locais e o estado da nuvem. Em caso de conflito, você recebe um aviso no cartão do jogo e nas notificações. Dá para jogar uma vez com a cópia local e decidir depois qual manter
- Em Downloads, você pode mudar a posição de um jogo na fila e ajustar o limite de velocidade. Cada download ativo tem um gráfico dos últimos dois minutos
- Em Estatísticas, confira as sessões de jogo de um período e veja suas conquistas mais recentes
- Filtre as movimentações no Histórico ou abra a página de um jogo pelo registro
- O novo tema Blush se junta aos temas claro, escuro e de alto contraste. No editor, verifique o contraste do texto sobre imagens claras e escuras dos jogos

### Alterado
- Clique no logotipo do Typhon para reduzir a barra lateral a ícones. Na parte inferior, veja qual jogo está em execução, sendo baixado, instalado ou movido
- Na biblioteca e na página do jogo, a arte do jogo define o fundo e a cor do botão Jogar. O Typhon converte automaticamente os temas personalizados da versão 1.x ao carregá-los
- Ative os dados salvos na nuvem do Typhon para cada jogo do Steam separadamente. A configuração geral não ativa a sincronização desses jogos
- Interrompa a verificação ou o reparo de arquivos pelo cartão de progresso
- Quando uma atualização precisa aguardar, a janela de atualização explica o motivo
- O Big Picture mostra o caminho escolhido para a biblioteca antes de criar a pasta
- Os amigos que estão jogando aparecem primeiro. Os nomes e avatares ficaram maiores

### Corrigido
- Se a unidade for desconectada durante a remoção, o jogo continuará na biblioteca
- Após uma restauração interrompida, o Typhon verifica os dados salvos antes de abrir o jogo, mesmo com os backups automáticos desativados
- A transferência de dados salvos de um jogo não atrasa mais a abertura de outro
- Se você escolher outra pasta enquanto a biblioteca estiver sendo movida, o Typhon manterá sua escolha ao concluir a operação

## 1.4.1 — 2026-11-09
As páginas dos jogos do catálogo abrem mais rápido, principalmente no primeiro acesso.

### Alterado
- Na primeira visita, a descrição, a capa e as capturas aparecem quase imediatamente. Dados do desenvolvedor, da distribuidora e do Steam que ainda não estiverem disponíveis serão carregados na próxima visita
- A capa e as capturas de tela são baixadas ao mesmo tempo

### Corrigido
- Os relatórios de erros não incluem mais respostas de excesso de solicitações nem indisponibilidade temporária do servidor durante atualizações

## 1.4.0 — 2026-11-09
Jogue títulos de PS1 a PS4, PSP e PS Vita com emuladores e baixe versões de console pelo catálogo. Vincule o Discord para controlar downloads e receber avisos pelo bot. No Mac, adicione jogos ao Steam.

### Adicionado
- Configure DuckStation, PCSX2, PPSSPP, RPCS3, Vita3K e shadPS4 em Configurações → Downloads → Emuladores ou use a busca por emuladores instalados. O Typhon não inclui nem baixa BIOS ou firmware
- Adicione à biblioteca imagens de console ou jogos extraídos. O Typhon identifica o título e reconhece pastas de PS3 pela estrutura. O RPCS3 instala arquivos .pkg na primeira execução
- A página do jogo separa versões de console e PC. A imagem baixada é instalada automaticamente e o botão Jogar aparece
- Se faltar a BIOS do PS1 ou PS2, o Typhon abre a pasta correta e tenta novamente quando a BIOS estiver lá. Se o emulador fechar logo após iniciar, o launcher indica onde investigar
- Se o RPCS3 já estiver aberto, o Typhon oferece fechá-lo antes de iniciar um jogo de PS3, pois o emulador não aceita duas instâncias
- Se faltar um emulador ao abrir um jogo pela bandeja, por um atalho ou pelo Steam, o launcher pede que você configure um
- Saia de jogos de PSP pelo menu de pausa do PPSSPP
- O botão Fechar jogo na sobreposição encerra o jogo ou o emulador em tela cheia após confirmação. O progresso não salvo será perdido
- Em Configurações → Geral → Discord, obtenha o código e use /profile no bot do Typhon. A conta mantém seu ID e nome do Discord até a desvinculação
- Ative o controle pelo Discord para usar /launcher no servidor do Typhon. Veja o jogo em execução e os downloads deste computador, pause, retome, inicie pela fila ou cancele um download. Desativado por padrão
- O painel /launcher se atualiza durante os downloads. O bot não pode iniciar jogos nem excluir arquivos
- Com a permissão de iniciar downloads pelo Discord, o botão de busca em /launcher pesquisa suas fontes e baixa na pasta padrão. Limite de 10 downloads pendentes. Requer o controle pelo Discord e vem desativado
- Ative os avisos para receber mensagens sobre downloads concluídos, com erro ou iniciados pelo Discord. O launcher envia o título do jogo ao servidor do Typhon para isso. Desativado por padrão
- Adicionamos um link para a comunidade do Discord em Sobre e Suporte
- No Mac, adicione jogos ao Steam para iniciá-los como faria pelo botão Jogar. Feche o Steam antes de adicionar jogos para que ele não sobrescreva a lista ao sair
- Links typhon:// abrem uma página de jogo ou uma pesquisa no catálogo. Eles nunca instalam nem iniciam jogos. A busca envia ao serviço de metadados apenas o título do jogo, sem o endereço da página

### Corrigido
- Corrigimos quedas de velocidade e interrupções em transferências na rede local, inclusive a espera indefinida quando o remetente ficava temporariamente inacessível
- Jogos recebidos pela rede local ou movidos na mesma unidade não ficam mais em modo somente leitura, o que impedia salvar dados e configurações junto ao executável
- A verificação não acusa mais danos quando o launcher altera seu próprio arquivo de serviço. A contagem indica quantos arquivos foram afetados
- A busca no catálogo não oculta mais o jogo base nem transfere suas versões para a página de outra edição
- Um clique com o botão direito no ícone da bandeja não reabre mais o menu após uma seleção
- No Windows, Biblioteca e Downloads continuam no menu da barra de tarefas quando os itens recentes estão desativados
- No Mac, a dica de pesquisa mostra ⌘K
- Os botões de Jogos instalados permanecem dentro da janela mesmo quando ela está estreita

## 1.3.1 — 2026-10-27
Adicione fontes grandes em segundo plano e continue usando o launcher. Corrigimos problemas nas páginas de jogos, nas listas de amigos e nos avisos de erro das fontes.

### Adicionado
- Minimize a janela de adição de fontes. O launcher avisa quando a operação termina ou falha. Fontes grandes podem levar um minuto ou mais
### Corrigido
- Jogos como Grand Theft Auto III voltaram a exibir capas e responder aos cliques quando o Steam repete requisitos de outro sistema. A correção vale também para o Big Picture
- Em Todos os jogos, role a lista de plataformas sem ultrapassar a janela
- Em Uso do disco, jogos nunca iniciados não recebem mais o aviso de que faz tempo que você não joga
- Molduras largas não deslocam mais os avatares e nomes na lista de amigos, nas solicitações, nas páginas de jogos, no chat ou na sobreposição
- Falhas ao atualizar uma fonte manualmente exibem uma única notificação com uma explicação clara
- Uma fonte cuja atualização foi interrompida não fica mais presa em Atualizando após reiniciar o launcher

## 1.3.0 — 2026-10-26
O feed de amigos mostra conquistas, análises, planos e tempo de jogo semanal. Jogos antigos ganharam opções de compatibilidade no Windows.

### Adicionado
- Na privacidade do perfil, escolha se os amigos veem quando você joga mais de uma hora na semana, desbloqueia conquistas, publica análises ou adiciona jogos à lista de pendências. Ao desativar uma categoria, os eventos anteriores também ficam ocultos
- Para mostrar conquistas aos amigos, o Typhon envia ao servidor quais você desbloqueou e quando. Isso só acontece com a conta conectada e a sincronização entre dispositivos ativada. Caso contrário, os dados ficam neste computador
- Nas propriedades de jogos antigos no Windows, veja a API gráfica e ative dgVoodoo2 ou DXVK. Os componentes vêm das páginas oficiais. Ao desativar a compatibilidade, os arquivos originais são restaurados
- Após uma falha no Windows, o Typhon consulta o registro do sistema e sugere como resolver o problema, por exemplo, instalar o Visual C++ ou DirectX ou ativar a compatibilidade. Você pode salvar os detalhes em um relatório
- Antes de iniciar o jogo, o Typhon faz um backup dos dados salvos. Na página do jogo, veja quanto jogou desde cada cópia e restaure a que quiser. Desative os backups em Configurações → Downloads
- Marque um jogo como concluído em 100% e registre a data da conclusão. Na biblioteca, filtre por status e ordene por status ou data de conclusão
- Após a primeira sessão, o Typhon sugere marcar o jogo como Em andamento. Ao desbloquear todas as conquistas, sugere Concluído em 100%
- O perfil mostra os jogos concluídos neste ano a quem pode ver sua biblioteca
- Use a seleção aleatória na biblioteca ou no Big Picture para escolher entre os jogos instalados, a biblioteca inteira, a lista de pendências ou uma coleção. Filtre por gênero ou por jogos que não abriu nos últimos 30 dias
- Inicie um dos cinco jogos recentes com o último perfil usado ou encerre a sessão pelo menu da bandeja. No Windows, esses jogos também aparecem no menu da barra de tarefas e no Iniciar
- Páginas sem downloads próprios mostram outras versões do jogo, incluindo remakes, remasterizações e outras edições. Jogos que não saíram para PC recebem uma indicação
- Vincule ao jogo uma versão semelhante encontrada pelo launcher. Esse vínculo fica neste computador
- As molduras de avatar concedidas à sua conta aparecem no perfil, na lista de amigos, no feed e nos demais locais onde seu avatar é exibido
- A partir da primeira atualização após a 1.3.0, o launcher pode baixar apenas as partes alteradas do programa
- Em Configurações → Sobre, volte à versão anterior. A opção aparece após a primeira atualização que guardar uma cópia da versão substituída
- Em Aparência ou Suporte, salve um guia para agentes de IA como o Claude Code e peça ajuda para criar um tema
- A seção Suporte inclui um link para a página de status dos serviços do Typhon
- Os temas podem mover a barra lateral para a direita, reordenar ou ocultar itens e centralizar a pesquisa
- Cole o texto de um tema gerado por um agente de IA em Configurações → Aparência para salvá-lo
- O launcher acompanha o arquivo do tema importado e exibe as alterações assim que você as salva no editor
- O editor de temas avalia o contraste de textos, botões e links em relação ao fundo com base nas diretrizes WCAG
- Teste um tema em toda a janela, incluindo o CSS e a disposição dos elementos. Se você não confirmar, o tema anterior será restaurado
### Alterado
- O gradiente ocupa todo o perfil e a cor de destaque pode acompanhar o tema
- O avatar fica centralizado na abertura da moldura e deixa espaço para a decoração
- O CSS de temas personalizados não pode carregar imagens ou fontes da internet, mesmo com grafias alternativas
- O Typhon reconhece mais variações de títulos, inclusive grafias em russo, ao associar versões aos jogos
- Os documentos de 25 de outubro de 2026 abrangem os novos eventos do feed, o envio de conquistas, a data de conclusão e as molduras pessoais. É necessário aceitá-los novamente
### Corrigido
- As opções do menu da bandeja não iniciam mais outro jogo nem fecham o launcher por engano
- Atalhos de jogos encaminham a solicitação diretamente ao launcher aberto, sem aguardar a inicialização de outra instância
- O Typhon não confunde mais pastas de cache com dados salvos ao criar backups ou sincronizar com a nuvem
- A importação do Steam ignora o exemplo Spacewar do Steamworks
- Os requisitos de um jogo instalado não apontam falta de espaço só porque o disco encheu depois da instalação
- No tema claro, o Big Picture não exibe mais texto branco sobre painéis brancos
- Clicar em uma imagem aberta pelo chat não fecha mais o launcher
- Duas verificações simultâneas de atualização não ocultam mais uma versão recém-publicada
- A opção de restaurar a aparência só aparece após uma alteração no tema, em vez de aparecer sempre que o launcher é aberto
- A exportação de temas fica indisponível enquanto há alterações pendentes, evitando a gravação da versão anterior

## 1.2.0 — 2026-10-21
Agende downloads, use o Typhon em um pen drive e confira conquistas e requisitos do sistema na página de cada jogo.

### Adicionado
- Defina os dias e horários dos downloads. Fora desses períodos, os downloads e o compartilhamento ficam pausados. A página Downloads mostra o próximo horário
- Use Baixar agora para permitir que um download específico continue fora do horário até terminar
- Pause ou reduza a velocidade dos downloads ao jogar. A regra vale desde a abertura do primeiro jogo até o fechamento do último e respeita as pausas manuais
- Crie um arquivo portable.txt vazio ao lado de typhon.exe para manter os dados na pasta data junto ao programa. A versão portátil funciona em um pen drive, recebe atualizações e pode ser usada junto com a instalada
- Jogos com um ID do Steam conhecido mostram conquistas com nomes e ícones na página do jogo
- Uma notificação avisa sobre cada conquista desbloqueada. Nesta versão, os desbloqueios ficam apenas no computador
- Na página do jogo e na instalação, compare o computador com os requisitos mínimos e recomendados
- A estimativa usa os nomes dos modelos e pode falhar. Os dados do equipamento ficam no computador
- O modo de jogo pode ativar o plano de alto desempenho, ocultar o launcher na bandeja e ajustar a prioridade durante uma partida
- Crie até oito perfis de inicialização nas propriedades do jogo, cada um com seu executável, argumentos e permissões
- Guarde códigos e lembretes na página do jogo. As anotações de até 4.000 caracteres são salvas automaticamente neste computador
- Veja em Uso do disco quanto espaço ocupam jogos, downloads, arquivos residuais, capturas de tela e backups
- Na página do jogo, confira dados do Steam sobre DLCs, controles e a pontuação no Metacritic
- O perfil de um amigo mostra os jogos em comum, o tempo de jogo de cada um e quais vocês dois jogaram recentemente
- Abra a página do jogo a partir de um download do catálogo para consultar a descrição e os requisitos

- Adicione pastas de jogos em outras unidades nas configurações da biblioteca e escolha uma delas ao instalar
- Personalize as cores de fundo e de destaque do perfil
- O editor de temas usa nomes mais claros para as cores e informa onde cada uma aparece
- A atualização de fontes mostra a etapa atual e o número de itens processados
- Envie até quatro imagens por mensagem no chat, com até 8 MB cada. Use o clipe ou cole as imagens da área de transferência
### Alterado
- A instalação calcula o espaço disponível na pasta escolhida e atualiza o valor sempre que você muda o destino
- Na mesma unidade, a versão portátil pode mover arquivos sem criar uma segunda cópia nem exigir o dobro do espaço
- O sino deixou de listar a porcentagem de cada download. Você recebe avisos quando um download termina ou falha
- Jogos ocultos também ficam invisíveis para os amigos. Essa preferência é sincronizada com a conta
- A importação do Steam exclui ferramentas e aplicativos como Proton, Steamworks e Wallpaper Engine
- Remover um jogo ou seus arquivos de download encerra automaticamente o compartilhamento desses arquivos
- Os documentos de 21 de outubro de 2026 incluem o modo portátil e as conquistas. É necessário aceitar a nova edição

- O catálogo carrega mais jogos quando você chega ao fim da página. Depois de uma falha, use o botão para tentar novamente
- A atualização de fontes ficou mais rápida. Os resultados de jogos identificados pelo servidor ficam em cache por uma semana
- A pesquisa do catálogo prioriza títulos exatos e depois os que começam com o texto pesquisado
- O botão de restaurar a aparência aparece por alguns segundos após uma mudança de tema
- Quando o servidor não responde, o aviso informa que o perfil veio do cache e oferece acesso ao status do serviço
### Corrigido
- Corrigimos a perda de partes já baixadas e o excesso de avisos de gravação incompleta no registro
- Cancelar a seleção de um arquivo ou pasta não gera mais um erro
- A comparação de requisitos reconhece frequências de processador e famílias de placas de vídeo, como GTX 700
- A tela de uso do disco não lista mais jogos removidos com tamanho desconhecido
- As reações do chat usam ícones próprios, inclusive no Windows 10

- O launcher encontra o WinRAR e o 7-Zip em outras pastas, mesmo se forem instalados depois que o Typhon for aberto
- Um pequeno arquivo de manifestos ao lado da pasta do jogo não faz mais o launcher tratar todo o download como um arquivo compactado
- Cancelar a extração remove apenas a pasta criada pela instalação e preserva as que já existiam
## 1.1.0 — 2026-10-19
Reúna jogos do Steam, GOG e Epic na biblioteca, sincronize dados salvos pela conta e personalize as opções de cada jogo.

### Adicionado
- Ative os dados salvos na nuvem nas configurações. É necessário entrar na conta e autorizar o envio
- A cópia na nuvem é verificada ao abrir o launcher, a cada cinco minutos e ao encerrar o jogo. Se as duas cópias mudarem, escolha qual manter
- Encontre jogos instalados pelo Steam, GOG e Epic nas configurações e adicione-os à biblioteca sem copiar nem alterar os arquivos
- A biblioteca acompanha novas instalações e remoções nos outros launchers
- Os cartões mostram se o jogo veio do Typhon, Steam, Epic ou GOG. Filtre a biblioteca por origem
- Adicione um jogo externo ao Steam pelo menu rápido e inicie-o por lá
- Nas propriedades do jogo, ajuste as opções de inicialização, o executável e a execução como administrador
- Adicione até 20 etiquetas por jogo e oculte jogos da biblioteca, do perfil e da seção para continuar jogando
- Crie coleções com filtros de etiquetas, gêneros e status e veja cada uma em sua própria seção na biblioteca
- Pressione Ctrl+F12 durante o jogo para fazer uma captura de tela. Mude o atalho nas configurações da sobreposição
- Consulte o tempo de jogo por dia e por título, além das sessões mais longas, na última semana, mês ou ano
- Acompanhe um jogo no catálogo para receber uma notificação quando uma versão aparecer nas suas fontes
- Se um jogo fechar com erro logo ao abrir, o Typhon indica a causa provável e sugere verificar os arquivos ou instalar os componentes necessários

### Alterado
- Ao mover um jogo, escolha a pasta de destino. O launcher cria a subpasta do jogo dentro dela
- O catálogo exibe imediatamente a primeira página recebida nos últimos 30 minutos e a atualiza em segundo plano
- A edição de 16 de outubro de 2026 dos documentos inclui jogos acompanhados, estatísticas diárias e capturas de tela

### Corrigido
- Se a movimentação de um jogo for interrompida, o launcher recupera uma cópia utilizável na próxima inicialização
- A pasta antiga só é excluída após a verificação da cópia. Se você continuar jogando na pasta antiga, o Typhon preserva os dados
- Abrir um atalho de jogo não muda mais o ícone do Typhon na barra de tarefas
- O menu rápido do jogo mostra mensagens de erro legíveis em vez de códigos internos

## 1.0.2 — 2026-10-13
A tela de login explica as falhas. Se o pedido de exclusão da conta não chegar ao servidor, sua sessão permanece aberta.

### Alterado
- Os formulários de login e cadastro destacam os campos obrigatórios vazios sem enviar a solicitação
- Durante o login ou cadastro, a troca de formulário fica bloqueada para que a resposta apareça na tela correta

### Corrigido
- A tela de login informa quando a conta está suspensa e indica a seção Suporte
- Ao tentar cadastrar um endereço que não recebe mensagens, o aviso aparece junto ao campo de e-mail
- Se o pedido de exclusão não chegar ao servidor, o Typhon mantém a sessão aberta
- Se não for possível ler as credenciais salvas no sistema, o launcher mostra uma explicação clara
- Uma resposta vazia do servidor sobre o perfil não é mais aceita como login bem-sucedido
