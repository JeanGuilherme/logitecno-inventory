# LogiTecno Inventory

Ferramenta de coleta de inventário de hardware. Boota por pendrive em qualquer PC
x86, coleta dados de DMI, CPU, memória, discos e rede, grava um JSON no próprio
pendrive e desliga a máquina. Não depende de sistema operacional instalado, de
rede ou de operador treinado.

Opera em dois modos:

- **Com operador**: mostra o hardware na tela, pede o ID MSCM, grava e espera
  ENTER para desligar.
- **Headless**: coleta, grava e desliga sem intervenção. Para máquina sem monitor
  ou teclado.

---

## Como funciona

1. GRUB (UEFI ou BIOS) carrega o kernel do host de build e um initramfs próprio.
2. O `/init` (busybox, PID 1) carrega drivers de vídeo, teclado, armazenamento e
   rede, e monta a partição FAT do pendrive.
3. O agente Go, estático, coleta o inventário via `dmidecode`, `/sys` e `/proc`.
4. Grava o registro em `coletas/queue.jsonl`, incrementa o ID no `config.env` e
   tenta enviar ao webhook.
5. Mostra o resumo, espera ENTER e o `/init` desmonta o pendrive e desliga.

A fonte da verdade é o pendrive. O webhook é conveniência, nunca dependência.

---

## Requisitos da máquina de build

Ubuntu 24.04 com kernel 6.8 (testado em `6.8.0-151-generic`).

```
sudo apt install -y parted dosfstools util-linux grub-pc-bin grub-efi-amd64-bin \
    cpio kmod zstd xz-utils gzip file libc-bin dmidecode busybox-static \
    ca-certificates qemu-system-x86 ovmf
```

Go em `/usr/local/go/bin/go` (ou outro caminho via `GO_BIN`).

O kernel do host precisa de **framebuffer** para a tela funcionar. Confirme:

```
grep -E '^CONFIG_(FRAMEBUFFER_CONSOLE|DRM_SIMPLEDRM|SYSFB_SIMPLEFB|DRM_FBDEV_EMULATION)=' /boot/config-$(uname -r)
```

Todos precisam ser `=y` ou `=m`. O build falha de propósito se não houver
nenhum driver de framebuffer disponível.

---

## Build

```
cd ~/logitecno-inventory
sudo -E env "PATH=$PATH" ./build/build-usb.sh
```

Saída: `iso/logitecno-usb.img` e log em `build/logs/build-<data>.log`.

Variáveis opcionais:

| Variável | Padrão | Efeito |
|---|---|---|
| `IMG_SIZE` | `2G` | Tamanho da imagem |
| `SKIP_BUILD` | `0` | `1` reutiliza `build/work/collect` já compilado |
| `GO_BIN` | autodetectado | Caminho do binário Go |

O build executa 8 etapas, e falha em vez de gerar imagem incompleta:

1. Pré-requisitos e diagnóstico de vídeo do kernel do host.
2. Compilação do agente estático (`CGO_ENABLED=0`).
3. Montagem do initramfs: busybox, `dmidecode` com bibliotecas, módulos com
   dependências resolvidas via `modules.dep`, agente e CA bundle.
4. Criação da imagem de disco com tabela MBR e uma partição FAT32.
5. Formatação FAT32 com rótulo `LOGITECNO`.
6. Cópia de kernel, initramfs, agente e `config.env`.
7. Instalação de GRUB UEFI (`--removable`) e BIOS.
8. Resumo.

A verificação do passo 3b exige `fat`, `vfat`, `usb-storage`, `sd_mod`, `ahci`,
`nvme`, `usbhid` e `hid-generic` no initramfs. Sem eles, o build morre.

---

## Gravar no pendrive

```
sudo ./build/flash-usb.sh /dev/sdX
```

⚠️ Apaga o dispositivo inteiro. Confirme o destino com `lsblk` antes.

**Regravar o pendrive zera o contador de ID MSCM.** Antes de regravar, anote o
último ID usado e coloque-o no `config.env.example` ou ajuste depois no pendrive.
Se você acabou de regravar e não anotou, o próximo ID volta ao valor do exemplo e
os próximos 200 registros repetem numeração.

---

## Testar no QEMU

```
sudo ./build/test-qemu.sh uefi
sudo ./build/test-qemu.sh bios
```

Modos disponíveis: `bios`, `uefi` (ambos em `-display curses`), `gtk` (janela
gráfica) e `serial` (só mensagens do kernel — **não mostra a tela do agente**).

Para sair do modo curses: `Ctrl+A`, depois `X`.

O QEMU precisa de `-netdev user -device e1000` para que o teste de rede seja
válido. Sem isso, "sem rede" no teste não prova nada sobre a máquina real.

---

## `config.env`

Fica na raiz do pendrive. É lido pelo agente e reescrito por ele.

| Chave | Padrão | Descrição |
|---|---|---|
| `LOTE` | — | Identifica a operação inteira. Fixo. **Nunca é alterado pelo agente.** |
| `ID_MSCM` | — | ID da máquina. Sugestão; o agente incrementa após cada coleta. |
| `ID_FORNECEDOR` | vazio | Gravado automaticamente após a primeira digitação, vira sugestão. |
| `SEM_PROMPT` | `0` | `1` = não pede nada na tela. Obrigatório sem teclado. |
| `CONFIRMAR` | `1` | `1` = espera ENTER final. Ausente equivale a `1`. |
| `TEMPO_CONFIRMA` | `0` | `0` = espera infinita. `N` = desliga após N segundos. |
| `WEBHOOK_URL` | vazio | Vazio = apenas gravação local. |
| `WEBHOOK_TOKEN` | vazio | Enviado como `Authorization: Bearer`. |
| `WEBHOOK_TIMEOUT` | `12` | Timeout do POST, em segundos. |
| `WEBHOOK_INSECURE` | `0` | `1` desativa validação TLS. Usar só em teste. |
| `OFFLINE` | `0` | `1` = nunca tenta rede. |
| `DEBUG` | `0` | `1` grava `coletas/ultimo.json` com o inventário completo. |

`LOTE` e `ID_MSCM` são coisas diferentes: lote identifica a operação, ID identifica
a máquina. O agente **nunca** toca na linha `LOTE`.

### Exemplo

```bash
LOTE=MSCM-2026-LOTE-001
ID_MSCM=000600
ID_FORNECEDOR=
SEM_PROMPT=0
CONFIRMAR=1
TEMPO_CONFIRMA=0
WEBHOOK_URL=
WEBHOOK_TOKEN=
WEBHOOK_TIMEOUT=12
WEBHOOK_INSECURE=0
OFFLINE=1
DEBUG=0
```

---

## Saída no pendrive

```
/config.env                     configuração do lote (reescrita a cada coleta)
/coletas/queue.jsonl            um registro JSON por linha, acumulativo
/coletas/ultima-sessao.log      saída completa do agente na última execução
/coletas/boot.log               diagnóstico de vídeo, rede, filesystems e módulos
/coletas/boot-init.log          log do /init até o mount
/coletas/ultimo.json            inventário completo (só com DEBUG=1)
```

---

## Formato do JSON

Um objeto por linha em `queue.jsonl`.

| Campo | Tipo | Descrição |
|---|---|---|
| `schema_version` | string | Versão do formato |
| `collected_at` | timestamp | Data/hora da coleta |
| `hostname` | string | Hostname da máquina |
| `manufacturer` | string | Fabricante (DMI) |
| `model` | string | Modelo comercial |
| `model_code` | string | Código do modelo |
| `product_version` | string | Versão do produto |
| `serial` | string | Serial da máquina |
| `board_serial` | string | Serial da placa-mãe |
| `board_name` | string | Nome da placa-mãe |
| `chassis_type` | string | Tipo de gabinete |
| `chassis_code` | int | Código numérico do gabinete (SMBIOS) |
| `bios_vendor` | string | Fabricante da BIOS |
| `bios_version` | string | Versão da BIOS |
| `bios_date` | string | Data da BIOS |
| `firmware_type` | string | `UEFI` ou `Legacy` |
| `cpu` | string | Modelo do processador |
| `ram_bytes` | uint64 | Total de memória |
| `ram_modules` | array | `slot`, `type`, `size_bytes`, `speed_mhz` |
| `ram_slots_total` | int | Slots físicos |
| `ram_slots_free` | int | Slots livres |
| `disks` | array | `name`, `type`, `size_bytes`, `transport`, `model` |
| `macs` | array | Endereços MAC |
| `lote` | string | Lote da operação |
| `id_mscm` | string | ID da máquina |
| `id_fornecedor` | string | ID do fornecedor |
| `network` | objeto | `online`, `dest`, `ping_ok`, `interface`, `ip`, `gateway`, `dns`, `http_status`, `attempts`, `duration_ms`, `reason` |
| `errors` | array | Avisos da coleta |

`network` é gravado **antes** do envio, então descreve a pilha no momento da
coleta. O resultado do POST aparece em `http_status`, `attempts` e `reason`.

---

## ID MSCM

- Incrementa preservando o zero-padding: `000600` → `000601`.
- É **reservado antes** de gravar o registro. Se faltar energia entre as duas
  operações, perde-se um número (inofensivo) em vez de duplicar um ID, que
  quebraria a rastreabilidade.
- Se o operador digitar um ID diferente da sugestão, o próximo é calculado a
  partir do ID **usado**, não do valor anterior do config.
- O agente avisa em vermelho na tela se o ID já existe em `queue.jsonl`.
- Erro de digitação não passa: apenas valores numéricos são aceitos, com até 3
  tentativas antes de cair na sugestão.

### Unicidade entre pendrives

Cada pendrive tem seu próprio `config.env`, e todos começam no mesmo ID se você
copiar a imagem. Com vários pendrives no mesmo lote, você terá IDs repetidos.

**Numere faixas por pendrive**: pendrive A `000001–009999`, pendrive B
`010000–019999`. É a única garantia que não depende de código.

---

## Webhook

Envio best-effort, sempre **depois** da gravação local.

- 3 tentativas com backoff de 1s, 2s e 3s.
- `Content-Type: application/json`, `User-Agent: LogiTecno-Inventory/<versão>`.
- Cabeçalhos extras: `X-Lote` e `X-Id-Mscm`.
- Timeout padrão de 12s por tentativa.
- Qualquer status 2xx é sucesso.
- O motivo de cada falha aparece na tela, nunca apenas "sem rede".

O `initramfs` inclui drivers de rede, `udhcpc` com script de configuração de IP,
rota e DNS, e o CA bundle de `/etc/ssl/certs`. Sem o CA bundle, todo HTTPS falha
com "certificate signed by unknown authority".

**Idempotência é responsabilidade do receptor.** O retry pode entregar o mesmo
registro duas vezes. Use `lote + id_mscm` como chave única no lado do servidor.

---

## Diagnóstico quando a tela falha

Se a máquina bootar mas a tela ficar preta, o sistema está rodando. Monte o
pendrive e leia `coletas/boot.log`:

```
sudo losetup --find --show --partscan iso/logitecno-usb.img
sudo mkdir -p /mnt/img && sudo mount /dev/loop0p1 /mnt/img
grep -iE 'fb0|simpledrm|efifb|Console: switching' /mnt/img/coletas/boot.log
```

Interpretação:

- `fb0: OK (simpledrmdrmfb)` → framebuffer existe; o problema é o console, não o vídeo.
- `fb0: AUSENTE` → o driver de framebuffer não carregou. Veja a seção `--- drm no dmesg ---`.
- `boot.log` não existe → o boot parou antes do mount. O problema é armazenamento
  ou GRUB, não vídeo.

A entrada "LogiTecno Inventory (diagnostico)" no menu do GRUB sobe com
`loglevel=7`, mostrando o boot completo.

---

## Problemas conhecidos

| Sintoma | Causa | Solução |
|---|---|---|
| Tela preta, só `EFI stub: Loaded initrd` | Sem framebuffer ou `/dev/fb0` não criado | Ver `coletas/boot.log`; usar entrada de diagnóstico |
| `Volume was not properly unmounted` | Desligamento sem `umount` | O `/init` desmonta antes do `poweroff`; se persistir, `fsck.vfat -a` na imagem |
| Console e mensagens do kernel aparecem sobre a tela | `printk` não silenciado | `dmesg -n 1` é a primeira linha do `/init`; cmdline com `quiet loglevel=3` |
| "não detecta rede" | Sem driver, sem DHCP, sem DNS ou `OFFLINE=1` | Ver `--- rede ---` no `boot.log` |
| HTTPS com "certificate is not yet valid" | Relógio errado (bateria CMOS) | O `/init` roda `hwclock -s` e `ntpd -q` quando há rede |
| Build morre com "sem framebuffer" | Kernel do host sem `simpledrm`/`efifb`/`vesafb` | Trocar o kernel do host de build |
| IDs repetidos entre pendrives | Contadores independentes no mesmo lote | Numeração por faixa |

---

## Limitações conhecidas

- **Secure Boot**: o GRUB é instalado com `--removable`, sem `shim` assinado.
  Em máquina com Secure Boot **ativado**, o pendrive não boota. Isso inclui a
  maioria dos notebooks e desktops corporativos. Desative o Secure Boot na BIOS
  ou implemente cadeia assinada antes de operar em frota corporativa.
- **Legacy BIOS** não foi validado em hardware real.
- **Firmware de GPU** não está incluído. O boot usa `simpledrm`. GPUs que só
  funcionam com driver nativo (parte das AMD e NVIDIA) podem ficar sem tela.
- **Não valida firmware assinado por OEM** e não aplica política de segurança.
- Máquinas com disco NVMe em modo RAID/Intel RST podem não ser detectadas.
- Sem suporte a macOS ou ARM.
- Pendrive em modo somente-leitura faz todos os registros saírem com o mesmo ID.

---

## Estrutura do repositório

```
logitecno-inventory/
├── agent/                  # agente Go (compilado estático)
│   ├── main.go             # fluxo: coleta, IDs, gravação, resumo
│   ├── config.go           # leitura e escrita do config.env
│   ├── console.go          # telas, cores e formatação
│   ├── input.go            # leitura de teclado com e sem timeout
│   ├── collect.go          # coleta via dmidecode e /sys
│   ├── network.go          # estado de rede e envio ao webhook
│   ├── send.go             # POST do inventário
│   └── go.mod
├── build/
│   ├── build-usb.sh        # gera iso/logitecno-usb.img
│   ├── init                # PID 1 do initramfs
│   ├── config.env.example  # modelo copiado para o pendrive
│   ├── test-qemu.sh        # bios | uefi | gtk | serial
│   ├── flash-usb.sh        # grava a imagem no pendrive
│   ├── work/               # artefatos de build (não versionar)
│   └── logs/               # logs de build (não versionar)
└── iso/
    └── logitecno-usb.img
```

---

## Fluxo de operação recomendado

1. Antes do lote, preencha `LOTE`, `ID_MSCM` (primeiro número da faixa) e
   `ID_FORNECEDOR` no `config.env` do pendrive.
2. Em campo, um operador pluga o pendrive e liga a máquina pelo boot menu.
3. Confere a tela com a planilha do cliente, anota divergências, pressiona ENTER.
4. Ao fim do lote, consolide `coletas/queue.jsonl` de cada pendrive.
5. Valide `lote + id_mscm` como chave única antes de importar.

Para operação sem monitor, use `SEM_PROMPT=1` e `CONFIRMAR=0`. A máquina coleta e
desliga sozinha; o ID vem do `config.env` e o operador anota manualmente.