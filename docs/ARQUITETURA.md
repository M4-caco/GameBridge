# GameBridge — Arquitetura e decisões técnicas

Versão 0.1 · 15/12/2026

## 1. Análise do ambiente (Fase 1)

O desenvolvimento roda num servidor Linux na nuvem, **não no seu PC**. Encontrado:

| Item | Situação | Consequência |
|---|---|---|
| Go 1.24, Java 21, Gradle, Node, Rust, Python | instalados | Go compila `.exe` para Windows direto daqui |
| Android SDK / Google Maven / Gradle distributions | **bloqueados pela rede** | não dá para gerar APK aqui |
| .NET, NuGet, MinGW, Wine, Inno Setup/NSIS | ausentes ou bloqueados | sem instalador `.exe` por enquanto |
| GPU, Windows, celular, GameSir | inexistentes aqui | **nada de vídeo, NVENC, XInput ou controle pôde ser testado de verdade** |

## 2. Pesquisa: o que existe e está mantido

- **Sunshine** (LizardByte, GPL-3) — host de streaming ativo, com release em dezembro de 2026. Faz captura (Desktop Duplication / Windows Graphics Capture), codificação NVENC/AMF/QSV em H.264/HEVC/AV1, áudio, pareamento por PIN com TLS e criptografia do stream, e cria o controle virtual. Implementa o protocolo GameStream.
- **Moonlight Android** (GPL-3) — cliente maduro: decodificação por hardware (MediaCodec), controles USB/Bluetooth físicos com driver USB próprio para controles Xbox, 720p–4K, 30–120 FPS, estatísticas de latência na tela.
- **Controle virtual no Windows:**
  - **ViGEmBus** — *aposentado em 02/11/2023*, sem atualizações. Ainda funciona e é assinado, mas não deve ser a base de longo prazo.
  - **Virtual HID Broker (libvirtualhid, LizardByte)** — sucessor mantido, driver em modo usuário, integrado ao Sunshine atual. **Pago (licença)**. Emula Xbox 360/One/Series, DualSense etc., e também teclado/mouse via HID real (Raw Input).
  - Escrever nosso próprio driver: exige certificado EV e assinatura da Microsoft. Inviável e desnecessário.
- **GTA VI**: saiu em 19/11/2026 **só para PS5 e Xbox Series**. Não tem versão de PC anunciada (veja a seção 7).

## 3. Arquitetura definitiva

```
 ┌──────────── Android (Redmi Note 11 Pro 5G) ────────────┐        ┌──────────────── Windows 11 (RTX 4060) ────────────────┐
 │ GameSir X2 Pro (USB-C) ─► InputDevice / driver USB Xbox │        │ Sunshine                                               │
 │ Cliente Moonlight (fase 2: fork "GameBridge")           │◄─────► │  ├ captura (WGC / DDA) ─► NVENC HEVC ─► RTP/UDP        │
 │  ├ MediaCodec (decodificação HW)                        │  LAN   │  ├ áudio Opus                                           │
 │  ├ áudio de baixa latência                              │ cripto │  └ entrada ─► controle Xbox virtual (XInput)            │
 │  └ entrada ─► UDP criptografado                         │        │        (Virtual HID Broker ou ViGEmBus)                 │
 └─────────────────────────────────────────────────────────┘        │ GameBridge Host (nosso, bandeja)                       │
                                                                    │  ├ biblioteca: Steam, Epic, .exe/launchers ─► Sunshine │
                                                                    │  └ mapeamento controle ─► teclado/mouse por jogo       │
                                                                    └────────────────────────────────────────────────────────┘
```

**Por que não um protocolo próprio:** a especificação pede para não reinventar vídeo quando existe solução madura. Sunshine + Moonlight já entregam as prioridades 1–7 (entrada, captura, NVENC, decodificação HW, áudio, estabilidade, qualidade) com anos de otimização. Refazer isso levaria meses e ficaria com latência pior.

**Por que isso resolve o problema do Steam Link:** o Steam Link só traduz o controle para jogos que passam pelo Steam Input. O Sunshine cria um **controle Xbox virtual no nível do sistema**, visível para qualquer processo via XInput. Steam, Epic, Xbox PC, `.exe` solto ou launcher alternativo: todos enxergam um controle Xbox comum. Para jogos que já estão abertos, basta usar o app "Desktop" do Sunshine.

## 4. Tecnologias escolhidas

| Necessidade | Escolha | Motivo |
|---|---|---|
| Captura + codificação + transporte | Sunshine | mantido, NVENC, WGC/DDA, UDP, FEC |
| Controle Xbox virtual | Virtual HID Broker (recomendado) / ViGEmBus (gratuito, aposentado) | únicos caminhos assinados; o Sunshine suporta os dois |
| Cliente Android | Moonlight (agora) → fork GameBridge (fase 2) | já reconhece o GameSir e usa MediaCodec |
| Segurança | pareamento por PIN + TLS do Sunshine; companion só fala com `localhost` | nada exposto além das portas do Sunshine na LAN |
| Companion Windows | Go, binário único, sem runtime | compila daqui, sem instalar .NET |
| Senha do Sunshine | DPAPI do Windows | só o seu usuário do Windows consegue ler |
| Mapeamento teclado/mouse | XInput → SendInput com *scan codes* a 250 Hz | jogos DirectInput/Raw Input leem scan codes |

**Configuração inicial para o seu hardware:** HEVC, 1080p60, 20–30 Mbps, Wi-Fi 5 GHz (PC no cabo). Depois teste 1080p90/120: a tela do Redmi aguenta 120 Hz, mas o decodificador do Snapdragon 695 pode não segurar. As opções do Moonlight já respeitam o que o aparelho suporta.

## 5. Estrutura dos projetos

```
gamebridge/
├─ host/                    GameBridge Host (Windows, Go)
│  ├─ main.go               CLI: tray | scan | sync | set-password | pad | config
│  ├─ library.go            leitores Steam (VDF/ACF), Epic (.item), executáveis personalizados
│  ├─ sunshine.go           cliente da API do Sunshine (só localhost, Basic auth)
│  ├─ mapper.go             perfis controle→teclado/mouse (zona morta radial, curva, sem tecla presa)
│  ├─ keys.go               scan codes + estruturas SendInput
│  ├─ platform_windows.go   XInput, SendInput, janela em foco, DPAPI, registro
│  ├─ tray_windows.go       ícone de bandeja e status
│  ├─ logic_test.go         testes
│  └─ third_party/          systray, x/sys, dbus (copiados do GitHub para compilar offline)
├─ android/                 patch do fork do Moonlight (QR, marca GameBridge, CI)
├─ dist/                    gamebridge.exe (bandeja), gamebridge-cli.exe (console)
└─ docs/
```

## 6. Plano de execução e estado

| Fase | Item | Estado |
|---|---|---|
| 1 | Análise, pesquisa, arquitetura | ✅ feito |
| 2 | Host: biblioteca + sincronização com o Sunshine | ✅ código + testes automatizados (servidor Sunshine simulado) · ⏳ falta testar no seu PC |
| 2 | Host: mapeamento teclado/mouse por jogo | ✅ lógica testada · ⏳ injeção real falta testar no Windows |
| 2 | Host: bandeja com status (Sunshine, controle virtual, janela ativa) | ✅ compila · ⏳ falta testar no Windows |
| 2 | Streaming + controle virtual | ⏳ usa Sunshine/Moonlight; precisa do seu teste (INSTALACAO.md) |
| 2 | App Android GameBridge (fork do Moonlight) com pareamento por QR | ✅ código escrito · ❌ **não compilado** (SDK bloqueado aqui) → GitHub Actions |
| 2 | Host: QR code + aprovação automática do PIN no Sunshine + detecção periódica de jogos | ✅ código + testes (Sunshine simulado) · ⏳ falta testar no seu PC |
| 2 | Biblioteca Xbox PC (Microsoft Store) | ⏳ pendente: por enquanto via "Desktop" ou entrada personalizada |
| 3 | Testes com Steam, .exe externo, launchers | ⏳ depende do seu PC |
| 3 | Vodka + GTA VI | ❌ **não testado** (seção 7); a compatibilidade genérica com processos externos está implementada |
| 4 | Medir latência real | ⏳ use as estatísticas do Moonlight (tecla de atalho na tela de stream) |
| 5 | APK, instalador EXE | ⏳ APK precisa do Android SDK (bloqueado aqui → GitHub Actions ou sua máquina); instalador: Inno Setup |

**Nenhuma funcionalidade foi testada em hardware real.** O que está ✅ passou nos testes automatizados no Linux e compila para Windows. Só isso.

## 7. Aviso sobre "Vodka + GTA VI"

O GTA VI saiu em 19/11/2026 apenas para PS5 e Xbox Series X|S. A Rockstar não lançou versão para PC. Qualquer launcher ou download que diga rodar "GTA VI no PC" hoje é falso, e esse tipo de oferta é um meio comum de espalhar malware e ladrões de senha. Recomendo passar o Vodka e o que ele instalou no Windows Defender (verificação offline) e no VirusTotal, e trocar senhas importantes se algo aparecer.

O GameBridge não depende disso. Qualquer `.exe` ou launcher legítimo funciona de dois jeitos:
1. **entrada personalizada** em `custom_games` (aparece na biblioteca do Moonlight);
2. **app "Desktop"** do Sunshine: você abre o jogo como quiser e joga pelo stream.

## 8. Limitações e alternativas

1. **Licença GPL-3:** um fork do Moonlight distribuído precisa ter o código aberto. Para uso pessoal, tudo bem.
2. **Anti-cheat:** alguns jogos rejeitam entrada injetada (SendInput). O controle virtual (driver) é aceito com muito mais frequência. Com o Virtual HID Broker, teclado e mouse também passam como HID real.
3. **ViGEmBus é aposentado.** Funciona hoje, mas uma atualização do Windows pode quebrá-lo. O Virtual HID Broker é o caminho mantido.
4. **Entrada dupla:** com o mapeamento ligado, o jogo também vê o controle virtual. Para jogos sem suporte a controle isso não importa. Para os outros, não crie perfil.
5. **Celular sem acesso:** este ambiente não alcança sua rede local nem o seu celular. Todos os testes de hardware dependem de você.
