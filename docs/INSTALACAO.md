# GameBridge — Instalação e primeiro teste

## Parte A — Validar o caminho principal (≈15 min, sem código nosso)

1. **PC: instale o Sunshine.** Use o instalador oficial `Sunshine-Windows-AMD64-installer.exe` (github.com/LizardByte/Sunshine/releases) ou `winget install LizardByte.Sunshine`.
2. **PC: driver do controle virtual.** Escolha uma opção:
   - **Virtual HID Broker** (pago, mantido): github.com/LizardByte/libvirtualhid/releases
   - **ViGEmBus 1.22** (gratuito, aposentado): o instalador do Sunshine oferece instalar.
3. Abra `https://localhost:47990`, crie usuário e senha. Em **Configuration › Input**:
   - Gamepad: **Xbox 360** (ou Xbox Series, com o Broker)
   - Encoder: **NVENC**
4. **Celular: instale o Moonlight** (Play Store ou github.com/moonlight-stream/moonlight-android).
5. **Celular, nas configurações do Moonlight:**
   - Resolução 1080p, 60 FPS, HEVC, 20 Mbps
   - Ative "Mostrar estatísticas de desempenho"
   - Se o GameSir não responder, ative "Substituir driver de controle do Android"
6. Conecte o GameSir. No Moonlight, toque no PC. Digite o PIN em `https://localhost:47990` › PIN.
7. Abra **Desktop** e depois qualquer jogo, inclusive um que não seja da Steam. No PC, abra `joy.cpl`: deve aparecer o **Controlador Xbox 360**.

**Se isso funcionar, o seu problema principal (controle em jogos fora da Steam) já está resolvido.** O resto do GameBridge adiciona conforto.

## Parte B — Jeito fácil (app GameBridge + QR code)

1. Baixe `GameBridge.apk` (celular) e `gamebridge.exe` (PC) em https://github.com/M4-caco/GameBridge/releases/tag/latest
2. No PC, com o Sunshine aberto, abra `gamebridge.exe`. A janela do GameBridge abre; na primeira vez ela pede o usuário e a senha do Sunshine.
3. Em **Início**, clique em **Gerar QR code**.
4. No app GameBridge, toque no **botão laranja de QR code** e aponte para a tela do PC. O app pareia sozinho e abre a lista de jogos.

O QR vale por 2 minutos e serve uma vez só. Os jogos são detectados ao abrir o GameBridge e a cada 10 minutos.

## Parte C — GameBridge Host (detalhes)

1. Copie `gamebridge.exe` e `gamebridge-cli.exe` para uma pasta, por exemplo `C:\GameBridge`.
2. No terminal da pasta:
   ```
   gamebridge-cli config          (cria %AppData%\GameBridge\config.json e mostra o caminho)
   gamebridge-cli set-password    (senha da interface web do Sunshine, salva com DPAPI)
   gamebridge-cli scan            (lista os jogos encontrados)
   gamebridge-cli sync            (adiciona ao Sunshine os jogos que faltam; nunca apaga nada)
   gamebridge-cli pad             (com o Moonlight conectado: mostra o controle virtual reagindo ao GameSir)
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

## Me envie o resultado

O que funcionou ou falhou em cada passo, a saída de `gamebridge-cli scan` / `sync` / `pad`, e a latência que o Moonlight mostra. É com isso que eu sigo para as fases 3 e 4.

## Jogar no PC de outra pessoa (convidado)

1. No PC com os jogos: PRO2SIR → Outro PC → Deixar alguém jogar aqui → **Criar código** → **Copiar mensagem** e mande para a pessoa.
2. No outro PC: instalar o `PRO2SIR-Setup.exe`, escolher **Vai jogar em outro PC**, abrir e colar a mensagem inteira em **Outro PC → Jogar em outro PC**.

Decisões técnicas:

- O código (`PRO2SIR-` + base32) leva os endereços do PC (rede local, IPv6 fixo, IPv4 público quando não há CGNAT), o PIN de uso único e uma soma de verificação. Vale 10 minutos; criar outro código ou QR cancela o anterior.
- Nada passa por servidor nosso. Entre casas diferentes é preciso IPv6 nas duas pontas ou portas abertas no roteador (UPnP).
- O convidado recebe só as permissões de listar, ver, abrir jogos e usar controle (`permGuest`).
- O PC convidado usa o Moonlight portátil oficial, baixado para a pasta do PRO2SIR; o pareamento roda sem janela e a lista de jogos é lida direto do serviço, com o certificado fixado.
- O job **Teste real** do CI instala o serviço num Windows, pareia, lista, abre um jogo, remove o convidado e pareia de novo.

## Jogar no iPhone

1. No PC: PRO2SIR → Celular → **iPhone** → **Conectar iPhone**. Aponte a câmera do iPhone para o QR code: ele abre o **Moonlight** (gratuito) na App Store. Instale.
2. Com o iPhone no Wi-Fi de casa, abra o Moonlight e toque em **Permitir** quando ele pedir acesso à rede local.
3. Toque no seu PC. Aparece um número de 4 dígitos: digite no PRO2SIR e clique em **Conectar**. Se o PC não aparecer, toque em **Add Host Manually** e digite o endereço mostrado no PRO2SIR.
4. No Moonlight, toque em **Settings** e, em **Resolution**, escolha **Full** (a tela inteira do iPhone). **1080p** também serve, mas deixa faixas pretas dos lados, porque a tela do iPhone é mais larga.
5. Toque no PC e escolha o jogo. Ele abre deitado e em tela cheia. Para sair: deslize a partir da borda esquerda, ou segure Select + Start + LB + RB no controle.

Sem controle conectado, o Moonlight mostra botões na tela (**On-Screen Controls**, em Settings). Fora de casa vale o mesmo do Android: PRO2SIR → Celular → Jogar fora de casa.

Isso é feito uma vez só. O iPhone recebe os mesmos jogos e as mesmas permissões do celular Android do dono. O iPhone de outra pessoa entra como convidado: Outro PC → Deixar alguém jogar aqui → **Convidar um iPhone, Mac, Linux ou TV**.

Decisões técnicas (pesquisa de dezembro de 2026):

- **Por que não pelo navegador.** O Safari do iPhone não deixa uma página ocupar a tela toda, só um vídeo no tocador da Apple ([WebKit 206854](https://bugs.webkit.org/show_bug.cgi?id=206854)). Um site na Tela de Início tira as barras do Safari, mas no iOS 27, aberto com o iPhone deitado, perde uma faixa de 59 pontos da tela ([WebKit 336512](https://bugs.webkit.org/show_bug.cgi?id=336512)), e a barra de status volta a aparecer ([WebKit 301994](https://bugs.webkit.org/show_bug.cgi?id=301994)). Também seria preciso instalar um certificado no iPhone, manter mais um programa e abrir mais uma porta no PC. Os programas prontos para isso (moonlight-web-stream e Moonlight-Web, os dois GPL-3) ficam como opção se o iOS corrigir essas falhas.
- **Por que não um app PRO2SIR para iPhone.** Sem conta paga de desenvolvedor da Apple, um app instalado por fora da App Store para de abrir depois de 7 dias.
- **Por que o Moonlight da App Store.** É o mesmo motor do app Android do PRO2SIR, nativo e só na horizontal, sem barra de status. A conexão usa o pareamento e a criptografia que o serviço de transmissão já tem: nenhuma porta nova e nenhum programa a mais no PC.
- O iPhone cria o próprio número, então o PRO2SIR cancela o QR code e o convite abertos: eles responderiam ao iPhone com o número errado. O PRO2SIR só diz “conectado” quando o iPhone aparece na lista do serviço.
- O que o iPhone não tem: a barra de desempenho e os menus próprios do app Android do PRO2SIR. O Moonlight está em inglês.
- O que foi testado: o job **Teste real** pareia pelo número (errado e certo), confere as permissões e que a tela do jogo no PC fica do tamanho da tela do iPhone. À parte, o código do Moonlight 9.0.2 (a versão da App Store) rodou no simulador de iPhone (iOS 26) e mostrou a imagem de um computador deitada e sem barra nenhuma. Ainda não foi testado num iPhone de verdade, nem com controle.
