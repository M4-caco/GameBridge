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
2. No PC, com o Sunshine aberto, abra `gamebridge.exe`. Na primeira vez ele pede o usuário e a senha do painel do Sunshine numa janela do Windows.
3. No ícone da bandeja, escolha **Conectar celular (QR code)**.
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
