# PRO2SIR — Instalação

1. **PC:** baixe e abra o `PRO2SIR-Setup.exe` (https://github.com/M4-caco/GameBridge/releases/tag/latest). Ele instala sozinho tudo o que falta.
2. **Celular Android:** instale o `PRO2SIR.apk` da mesma página.
3. No PC, em **Início**, clique em **Gerar QR code**. No celular, toque no botão de QR code e aponte para a tela.

O QR vale por 2 minutos e serve uma vez só. Os jogos são detectados ao abrir o PRO2SIR e a cada 10 minutos.

## O que fica no PC

- O PRO2SIR fica em `%LocalAppData%\Programs\PRO2SIR`. O que roda com permissão de administrador (serviço de transmissão, leitor de temperatura) fica em `%ProgramFiles%\PRO2SIR`, onde só um administrador pode mexer, com o registro do que foi instalado (`instalado.json`) e do que aconteceu (`instalacao.log`).
- Cada parte é baixada do site oficial numa versão fixa e conferida (SHA-256) antes de rodar. O Windows pede permissão uma vez.
- Em **Aplicativos instalados** aparecem o PRO2SIR e, se o alto-falante virtual foi instalado, o VB-Cable. Um serviço que já estava no PC continua onde está, com a linha dele.
- **Desinstalar** o PRO2SIR oferece tirar tudo o que ele instalou, e só o que ele instalou.

## Detalhes (linha de comando)

1. Copie `gamebridge.exe` e `gamebridge-cli.exe` para uma pasta, por exemplo `C:\GameBridge`.
2. No terminal da pasta:
   ```
   gamebridge-cli config          (cria %AppData%\GameBridge\config.json e mostra o caminho)
   gamebridge-cli set-password    (senha da interface web do Sunshine, salva com DPAPI)
   gamebridge-cli scan            (lista os jogos encontrados)
   gamebridge-cli sync            (adiciona ao Sunshine os jogos que faltam; nunca apaga nada)
   gamebridge-cli pad             (com o celular conectado: mostra o controle virtual reagindo ao GameSir)
   ```
3. Edite `config.json` para adicionar launchers e executáveis:
   ```json
   "custom_games": [
     { "name": "Meu Jogo", "exe": "D:\\Jogos\\MeuJogo\\jogo.exe", "args": "-windowed" }
   ]
   ```
4. Rode `gamebridge.exe` (fica na bandeja). Para iniciar com o Windows, ponha um atalho em `shell:startup`.

### Perfis teclado/mouse (jogos sem suporte a controle)

Em `profiles`, `process` é o nome do executável do jogo (veja "Janela ativa" no menu da bandeja). Ative em **Mapeamento teclado/mouse** na bandeja.

- **Botões:** `A B X Y LB RB LT RT LS RS START BACK DPAD_UP DPAD_DOWN DPAD_LEFT DPAD_RIGHT`
- **Teclas:** letras, `0–9`, `F1–F12`, `SPACE ENTER ESC TAB LSHIFT LCTRL LALT BACKSPACE UP DOWN LEFT RIGHT`
- **Mouse:** `LMB RMB MMB WHEELUP WHEELDOWN`
- `left_stick`: `"wasd"`, `"arrows"` ou `""`
- `right_stick_mouse`: velocidade, de 15 a 30 é um bom começo; 0 desliga.

## Jogar no PC de outra pessoa (convidado)

1. No PC com os jogos: PRO2SIR → Outro PC → Deixar alguém jogar aqui → **Criar convite**. Cole na conversa: o link abre no navegador, sem instalar nada. Para jogar pelo PRO2SIR instalado, use também **Copiar código**.
2. No outro PC: instalar o `PRO2SIR-Setup.exe`, escolher **Vai jogar em outro PC**, abrir e colar o código em **Outro PC → Jogar em outro PC**.

Decisões técnicas:

- O código (`PRO2SIR-` + base32) leva os endereços do PC (rede local, IPv6 fixo, IPv4 público quando não há CGNAT), o PIN de uso único e uma soma de verificação. Vale 10 minutos; criar outro código ou QR cancela o anterior.
- Nada passa por servidor nosso. Entre casas diferentes é preciso IPv6 nas duas pontas ou portas abertas no roteador (UPnP).
- O convidado recebe só as permissões de listar, ver, abrir jogos e usar controle (`permGuest`).
- O PC convidado usa o Moonlight portátil oficial, baixado para a pasta do PRO2SIR; o pareamento roda sem janela e a lista de jogos é lida direto do serviço, com o certificado fixado.
- O job **Teste real** do CI instala o serviço num Windows, pareia, lista, abre um jogo, remove o convidado e pareia de novo.

## Jogar no iPhone

Não precisa instalar nada: o jogo abre num site, no Safari. O mesmo site também abre no Android e no computador (Chrome ou Edge).

**No seu iPhone**

1. **O ícone.** No PC: PRO2SIR → **Conectar um aparelho** → **iPhone e navegador**. Aponte a câmera do iPhone para o QR code e toque no link amarelo. No Safari: **Compartilhar** → **Adicionar à Tela de Início** → **Adicionar**. Este link não tem segredo e não vence.
2. **A conexão.** No PC, **Ir para o passo 2** (na primeira vez o Windows pede a sua permissão: clique em Sim). Aponte a câmera para o novo QR code, toque no link amarelo e em **Copiar link**. Abra o ícone PRO2SIR e toque em **Colar link**: ele conecta e mostra os jogos. Também dá para copiar o link no PC e mandar para o iPhone por mensagem.
3. Conecte um controle Bluetooth no iPhone, ou use o da tela, toque num jogo e deite o iPhone. O jogo abre em tela cheia.
4. Para sair: segure Select + Start + LB + RB no controle, ou feche a tela cheia e toque em **Sair do jogo**.

Da próxima vez é só abrir o ícone. Sem ícone também dá: no passo 2, toque em **Jogar aqui, sem o ícone**. Em outro navegador, o link do passo 2 entra direto.

**No iPhone de outra pessoa**

PRO2SIR → Outro PC → Deixar alguém jogar aqui → **Criar convite**. A mensagem já fica copiada: é só colar na conversa. A pessoa toca no link da mensagem. O link vale 24 horas e entra uma vez só. Ela vê os jogos e joga com controle; não mexe no resto do PC. Para tirar o acesso: **Remover**, na mesma tela.

**De outra casa**

O mesmo link serve: o site tenta o caminho direto e, se ele demorar quase um segundo, combina outro com o PC ao mesmo tempo (veja “Como funciona”). O dono pode desligar isso em Celular → **Jogar no navegador fora de casa**. Se não conectar, a página diz se o PC não respondeu ou se a internet não deixou.

| Internet de quem joga | Internet do PC | Conecta? |
|---|---|---|
| Casa comum | Casa comum | Sim |
| Qualquer uma com IPv6 | Qualquer uma com IPv6 | Sim, se os roteadores deixarem passar a resposta do que saiu (o normal) |
| Sem IPv6, e a operadora troca a porta a cada destino (muitos dados móveis e CGNAT) | Casa comum | **Não**, a não ser que o roteador do PC mande a porta UDP 47997 para ele |
| Casa comum | Sem IPv6, e a operadora troca a porta a cada destino | **Não** |
| Rede que bloqueia UDP (empresa, escola, hotel) | Qualquer uma | **Não** |

Para funcionar em todas seria preciso um servidor repetindo o jogo inteiro no meio do caminho. O PRO2SIR não usa nenhum.

### Como funciona

- **O site** (pasta `site/`, publicada pelo GitHub Pages) é uma página parada: não tem segredo, não tem servidor nosso e não carrega nada de terceiros. Depois da primeira visita ela fica guardada no iPhone.
- **A ligação** é direta entre o iPhone e o PC, por WebRTC, sem ninguém no meio (a mesma ideia do WebRTC Direct da libp2p). O link diz, depois do `#`, onde está o PC, qual certificado ele tem de mostrar e um segredo de uso único. O navegador não manda essa parte para servidor nenhum.
- **De outra rede** o roteador do PC barra quem chega sem ser chamado. Os dois lados precisam mandar pacotes um para o outro ao mesmo tempo, e para isso trocam os endereços por servidores públicos de mensagens (rede Nostr, sem conta: `relay.primal.net`, `nos.lol`, `nostr.mom`, `relay.ditto.pub`, `relay.snort.social`; basta um funcionar). O endereço de cada lado vem de um servidor STUN do Google ou da Cloudflare. O jogo nunca passa por eles. O PC só fica ligado a eles enquanto há um link valendo ou um aparelho conectado, e a opção está ligada.
- **O PC** abre uma porta só, UDP 47997, e só quando há um link valendo ou um iPhone conectado. O vídeo H.264 e o som Opus saem do serviço de transmissão e vão para o iPhone sem recodificar. Quem recebe do serviço é a biblioteca moonlight-common-c (GPL-3), a mesma do app Android, dentro do próprio PRO2SIR.exe: não há programa a mais no PC.
- **Tela cheia:** o Safari do iPhone só deixa um vídeo ocupar a tela toda, então o jogo abre no tocador do próprio iPhone, a partir do toque no jogo.

### Segurança: o que cada proteção segura

| Ameaça | Proteção |
|---|---|
| Alguém na rede ou na internet procura a porta | Nada responde. O PC só atende um pacote assinado com a chave de um link que ainda vale ou de um iPhone conectado |
| Alguém se passa pelo PC | O certificado do PC está no link e fica gravado no iPhone. Com outro certificado, a ligação não se completa |
| Alguém copia o link | Ele entra uma vez só, vence (10 minutos o seu, 24 horas o do convite), pode ser cancelado e trava depois de 5 tentativas erradas. Quem abrir primeiro entra: mande só para a pessoa certa |
| O aplicativo de conversa abre o link para fazer a prévia | A prévia não recebe a parte depois do `#`, então não gasta o link |
| Alguém grava a conversa e repete | Cada ligação tem um desafio novo, e a resposta vale só para aqueles dois certificados |
| Um servidor de mensagens lê, muda ou repete o que passa por ele | Tudo vai cifrado e autenticado (AES-256-GCM) com uma chave que sai do link ou do aparelho conectado. Mensagem mudada, repetida ou velha é ignorada, e mesmo depois dela valem o certificado e a prova de identidade das linhas acima. O servidor vê os endereços de internet dos dois lados, o horário e um nome de assunto que não diz nada |
| Alguém copia os dados do site no iPhone | A chave do iPhone é criada nele e o navegador não deixa exportá-la. O PC guarda só a parte pública |
| Um convidado muda a página para mandar mais do que deve | O limite está no PC: cada iPhone é um aparelho separado no serviço de transmissão, e o convidado só tem permissão de ver jogos e usar controle |
| Convidado do site vê os programas do dono | O jogo abre numa tela virtual própria e os monitores ficam ligados (`ensure_primary`, aplicado antes de abrir e desfeito depois; `ownerKeepsScreens` e `tidyAfterGuest`). O PC só envia imagem e som enquanto o jogo cobre essa tela, conferindo a cada 60 ms (`guestscreen.go`). Janela do dono que cai nela volta para o monitor dele. Limites: o som é o do PC inteiro; quem joga pelo PRO2SIR de outro PC ou pelo app do celular não passa por esse filtro |
| iPhone perdido, convidado que não deve mais entrar | **Remover** derruba a ligação na hora e apaga o acesso |

O que isso não protege: um PC ou iPhone já invadido, e a conta do GitHub que publica o site (quem a controlar pode trocar a página).

### Por que assim (pesquisa de dezembro de 2026)

- Um site servido pelo próprio PC precisaria de um certificado instalado no iPhone, porque o Safari só libera controle e tela ligada em página segura. Com a página no GitHub e a ligação por WebRTC, isso não é preciso.
- Instalado na Tela de Início, um site no iOS 27 perde uma faixa da tela com o iPhone deitado ([WebKit 336512](https://bugs.webkit.org/show_bug.cgi?id=336512)). O tocador de vídeo do iPhone não tem esse problema, por isso o ícone também usa o tocador.
- O ícone da Tela de Início tem uma memória separada da do Safari. Por isso a ligação é em dois passos: o link de conectar é colado dentro do ícone, e a chave nasce nele. Quem já joga pelo Safari tem também o botão **Tela cheia pelo ícone**, que cria um link próprio para o ícone, com o mesmo acesso e removido junto.
- Um código curto para digitar no lugar do link foi descartado: ele teria de encontrar o PC só pelos servidores de mensagens, e um segredo curto poderia ser adivinhado por quem guardasse o que passa neles.

### O que foi testado

- No Windows do CI, com o serviço de transmissão de verdade e o Chrome no tamanho de um iPhone: abrir pelo link, ver os jogos, jogar com imagem em 2622x1206, botão do controle chegando ao serviço, voltar sem link, recarregar no meio do jogo, link usado recusado, convidado com permissão só de jogar e sem conseguir fechar o jogo do dono, iPhone removido recusado.
- No simulador de iPhone (iOS 26), com o Safari de verdade e um vídeo de teste: um toque abre o tocador do iPhone em tela cheia, sem barra nenhuma, com som, e o controle (simulado) continua sendo enviado.
- De outra rede, com o Chrome e um vídeo de teste, em duas redes separadas montadas no Linux do CI, cada uma com o seu roteador (`host/testdata/nat.sh`): conecta e joga entre duas casas comuns e, com IPv6 dos dois lados, em todas as combinações. Sem IPv6 e com um dos lados trocando de porta a cada destino, não conecta, e a página explica. Os servidores públicos de verdade foram testados à parte.
- **Ainda não testado:** num iPhone de verdade, com controle Bluetooth, entre duas casas de verdade, em dados móveis, e abrir pelo ícone da Tela de Início.
- O tocador do iPhone deixa uma margem preta fina em volta da imagem, para não passar por baixo do recorte da câmera.

### Publicar o site (uma vez)

No GitHub: repositório → **Settings** → **Pages** → em **Source**, escolha **GitHub Actions**. O job **Publicar o site** envia a pasta `site/` a cada mudança na `main`.
