#!/usr/bin/env bash
#
# LogiTecno Inventory — gera usb.img (disco cru, 1 particao FAT32, GRUB UEFI+BIOS)
# Kernel + initramfs proprio (busybox) + agente Go estatico + dmidecode.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"
WORK="$SCRIPT_DIR/work"
OUTDIR="$PROJECT_ROOT/iso"
IMG="$OUTDIR/logitecno-usb.img"

IMG_SIZE="${IMG_SIZE:-2G}"
VOL_LABEL="LOGITECNO"

LOGDIR="$SCRIPT_DIR/logs"
mkdir -p "$LOGDIR"
LOG="$LOGDIR/build-$(date +%Y%m%d-%H%M%S).log"
exec > >(tee -a "$LOG") 2>&1
echo "Log: $LOG"

log()  { printf '\n\033[1;36m[%s]\033[0m %s\n' "$1" "$2"; }
ok()   { printf '  \033[1;32mOK\033[0m %s\n' "$1"; }
warn() { printf '  \033[1;33mAVISO\033[0m %s\n' "$1"; }
die()  { printf '\n\033[1;31mERRO:\033[0m %s\n' "$1" >&2; printf 'Log: %s\n' "$LOG" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "execute com sudo"

require() { command -v "$1" >/dev/null 2>&1 || die "'$1' nao encontrado. Instale: $2"; }

# ============================================================ 1/8
log "1/8" "Verificando pre-requisitos"

require parted       "apt install parted"
require mkfs.vfat    "apt install dosfstools"
require losetup      "apt install util-linux"
require grub-install "apt install grub-pc-bin grub-efi-amd64-bin"
require cpio         "apt install cpio"
require depmod       "apt install kmod"
require unzstd       "apt install zstd"
require unxz         "apt install xz-utils"
require gunzip       "apt install gzip"
require file         "apt install file"
require ldd          "apt install libc-bin"
require dmidecode    "apt install dmidecode"

[[ -x /bin/busybox ]] || [[ -x /usr/bin/busybox ]] || die "busybox estatico ausente: apt install busybox-static"
BUSYBOX="$(command -v busybox)"
file "$BUSYBOX" | grep -q "statically linked" || die "$BUSYBOX nao e estatico"
ok "busybox: $BUSYBOX"

KREL="$(uname -r)"
VMLINUZ="/boot/vmlinuz-$KREL"
MODDIR="/lib/modules/$KREL"
KCONF="/boot/config-$KREL"
[[ -f "$VMLINUZ" ]] || die "$VMLINUZ nao existe"
[[ -d "$MODDIR" ]]  || die "$MODDIR nao existe"
ok "kernel: $VMLINUZ"

[[ -f "$PROJECT_ROOT/agent/go.mod" ]] || die "agent/go.mod ausente"
mkdir -p "$WORK"

log "1b" "Video no kernel do host"
if [ -f "$KCONF" ]; then
  grep -E '^CONFIG_(FRAMEBUFFER_CONSOLE|FB_EFI|FB_VESA|DRM_SIMPLEDRM|SYSFB_SIMPLEFB|DRM_FBDEV_EMULATION)=' "$KCONF" \
    | sed 's/^/  /' || true
else
  warn "$KCONF nao existe — nao consigo consultar o config do kernel"
fi

# ============================================================ 2/8
log "2/8" "Compilando agente estatico"

USER_HOME="$(getent passwd "${SUDO_USER:-$USER}" | cut -d: -f6)"
GO_BIN="${GO_BIN:-}"
if [[ -z "$GO_BIN" ]]; then
  if command -v go >/dev/null 2>&1; then
    GO_BIN="$(command -v go)"
  else
    for c in /usr/local/go/bin/go /usr/lib/go/bin/go /snap/bin/go \
             "$USER_HOME/go/bin/go" "$USER_HOME/sdk/go/bin/go"; do
      [[ -x "$c" ]] && GO_BIN="$c" && break
    done
  fi
fi
[[ -n "$GO_BIN" ]] || die "'go' nao encontrado. Use: sudo -E env \"PATH=\$PATH\" ./build/build-usb.sh"
ok "go: $GO_BIN"

export GOCACHE="$WORK/gocache"
export GOMODCACHE="$WORK/gomodcache"

if [[ "${SKIP_BUILD:-0}" == "1" && -x "$WORK/collect" ]]; then
  ok "reutilizando binario existente"
else
  ( cd "$PROJECT_ROOT/agent" && CGO_ENABLED=0 GOOS=linux "$GO_BIN" build \
      -trimpath -ldflags="-s -w" -o "$WORK/collect" . ) || die "falha ao compilar o agente"
fi

file "$WORK/collect" | grep -q "statically linked" || die "binario nao e estatico"
ok "agente: $(du -h "$WORK/collect" | cut -f1)"

# ============================================================ 3/8
log "3/8" "Montando initramfs"

rm -rf "$WORK/initramfs"
IR="$WORK/initramfs"
KROOT="$IR/lib/modules/$KREL"
mkdir -p "$IR"/{bin,sbin,proc,sys,dev,mnt,tmp,usr/bin} "$KROOT"

cp "$BUSYBOX"         "$IR/bin/busybox"; chmod 755 "$IR/bin/busybox"
cp "$SCRIPT_DIR/init" "$IR/init";        chmod 755 "$IR/init"
mkdir -p "$IR/agent"
cp "$WORK/collect"    "$IR/agent/collect"; chmod 755 "$IR/agent/collect"

# --- Splash de boot (opcional, mas validado) ---
LOGO=""
for c in "$SCRIPT_DIR/logo.png" "$SCRIPT_DIR/logo.jpg" "$SCRIPT_DIR/logo.jpeg"; do
  [ -f "$c" ] && LOGO="$c" && break
done

if [ -z "$LOGO" ]; then
  warn "sem logo em build/ — a tela mostrara apenas o banner de texto"
else
  ok "logo: $LOGO"
  if "$WORK/collect" --splash-check "$LOGO"; then
    cp "$LOGO" "$IR/logo.${LOGO##*.}"
    ok "splash: $(du -h "$IR/logo.${LOGO##*.}" | cut -f1)"
  else
    erro "logo invalido — corrija a imagem antes de gravar o pendrive"
    exit 1
  fi
fi

DMIDECODE="$(command -v dmidecode)"
cp -L "$DMIDECODE" "$IR/usr/bin/dmidecode"; chmod 755 "$IR/usr/bin/dmidecode"
if file -L "$DMIDECODE" | grep -q "dynamically linked"; then
  while IFS= read -r lib; do
    [ -f "$lib" ] || continue
    mkdir -p "$IR$(dirname "$lib")"
    cp -L "$lib" "$IR$lib"
  done < <(ldd "$DMIDECODE" 2>/dev/null | grep -oE '/[^ ]+')
fi
ok "dmidecode: $(du -h "$IR/usr/bin/dmidecode" | cut -f1)"

descomprimir() {
  case "$1" in
    *.zst) unzstd --rm -q "$1" 2>/dev/null || true ;;
    *.xz)  unxz   --rm -q "$1" 2>/dev/null || true ;;
    *.gz)  gunzip    -q    "$1" 2>/dev/null || true ;;
  esac
}

nome_de_path() { local b; b=$(basename "$1"); printf '%s' "${b%%.ko*}"; }

MODS_OK=0
MODS_AUSENTES=""
JA_COPIADOS=" "

copia_modulo() {
  local nome="$1"
  case " $JA_COPIADOS " in *" $nome "*) return 0 ;; esac
  JA_COPIADOS="$JA_COPIADOS$nome "

  local arq
  arq=$(find "$MODDIR/kernel" -name "${nome}.ko*" -print -quit 2>/dev/null || true)

  if [ -z "$arq" ]; then
    grep -qE "/${nome}\.ko" "$MODDIR/modules.builtin" 2>/dev/null && return 0
    MODS_AUSENTES="$MODS_AUSENTES $nome"
    return 0
  fi

  local rel="${arq#"$MODDIR/"}"
  local dst="$KROOT/$rel"

  if [ ! -f "$dst" ]; then
    mkdir -p "$(dirname "$dst")"
    if cp -a "$arq" "$dst" 2>/dev/null; then
      descomprimir "$dst"
      MODS_OK=$((MODS_OK + 1))
    fi
  fi

  local linha deps d
  linha=$(grep -m1 -F "${rel}:" "$MODDIR/modules.dep" 2>/dev/null || true)
  [ -n "$linha" ] || return 0
  deps="${linha#*: }"
  for d in $deps; do
    [ -f "$MODDIR/$d" ] || continue
    copia_modulo "$(nome_de_path "$d")"
  done
  return 0
}

# --- armazenamento (obrigatorio) ---
for m in fat vfat nls_cp437 nls_iso8859-1 nls_utf8 \
         scsi_mod sd_mod usb-storage uas libata libahci ahci \
         nvme-core nvme virtio virtio_ring virtio_pci virtio_blk; do
  copia_modulo "$m"
done

# --- teclado (obrigatorio: a tela de confirmacao espera Enter) ---
for m in usbcore xhci-hcd xhci-pci ehci-pci ohci-pci uhci-hcd \
         usbhid hid hid-generic i8042 serio atkbd; do
  copia_modulo "$m"
done

# --- video (obrigatorio: sem framebuffer nao ha tela) ---
for m in drm drm_kms_helper drm_shmem_helper drm_fbdev_shmem drm_ttm_helper \
         simpledrm efifb vesafb simplefb fb fbcon softcursor bitblit font; do
  copia_modulo "$m"
done

modprobe_list=""
for m in dmi-sysfs; do copia_modulo "$m"; done

# --- rede (opcional) ---
# --- rede (necessaria para o webhook) ---
for m in mii libphy mdio_devres realtek \
         e1000 e1000e igb ixgbe r8169 tg3 alx \
         virtio_net net_failover failover; do
  copia_modulo "$m"
done

# Firmware da r8169: alguns chips nao sobem link sem ele.
if [ -d /lib/firmware/rtl_nic ]; then
  mkdir -p "$IR/lib/firmware"
  cp -a /lib/firmware/rtl_nic "$IR/lib/firmware/" 2>/dev/null || true
  ok "firmware: rtl_nic"
fi

# CA bundle: sem /etc/ssl/certs o TLS do Go rejeita qualquer HTTPS.
CA=""
for c in /etc/ssl/certs/ca-certificates.crt /etc/pki/tls/certs/ca-bundle.crt; do
  [ -f "$c" ] && CA="$c" && break
done
if [ -n "$CA" ]; then
  mkdir -p "$IR/etc/ssl/certs"
  cp "$CA" "$IR/etc/ssl/certs/ca-certificates.crt"
  ok "CA: $(du -h "$IR/etc/ssl/certs/ca-certificates.crt" | cut -f1)"
else
  warn "CA bundle ausente — HTTPS vai falhar. apt install ca-certificates"
fi

for f in modules.builtin modules.builtin.modinfo modules.order; do
  [ -f "$MODDIR/$f" ] && cp "$MODDIR/$f" "$KROOT/$f" 2>/dev/null || true
done

for e in ko.zst ko.xz ko.gz; do
  find "$KROOT" -name "*.$e" -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done
done

depmod -b "$IR" "$KREL" 2>/dev/null || warn "depmod falhou"

ok "modulos copiados: $MODS_OK (+ dependencias)"
[ -n "$MODS_AUSENTES" ] && warn "nao existem como modulo no host:$MODS_AUSENTES"

# ============================================================ 3b
log "3b" "Verificacao"

tem_mod() {
  [ -n "$(find "$KROOT" -name "${1}.ko" -print -quit 2>/dev/null)" ] && return 0
  grep -qE "/${1}\.ko" "$KROOT/modules.builtin" 2>/dev/null && return 0
  return 1
}

FALTA=""
for m in fat vfat usb-storage sd_mod ahci nvme usbhid hid-generic; do
  if tem_mod "$m"; then
    printf '  \033[1;32mOK\033[0m    %-16s\n' "$m"
  else
    printf '  \033[1;31mFALTA\033[0m %-16s\n' "$m"
    FALTA="$FALTA $m"
  fi
done
[ -z "$FALTA" ] || die "ausentes no kernel do host:$FALTA"

FB=0
for m in simpledrm efifb vesafb simplefb; do
  if tem_mod "$m"; then
    printf '  \033[1;32mOK\033[0m    %-16s framebuffer\n' "$m"
    FB=1
  fi
done
if [ "$FB" -eq 0 ] && [ -f "$KCONF" ]; then
  if grep -qE '^CONFIG_(FB_EFI|DRM_SIMPLEDRM|FB_VESA)=y' "$KCONF"; then
    printf '  \033[1;32mOK\033[0m    %-16s embutido (=y)\n' "framebuffer"
    FB=1
  fi
fi
[ "$FB" -eq 1 ] || die "nenhum driver de framebuffer (simpledrm/efifb/vesafb) disponivel — a tela nao vai funcionar"

ZST=$(find "$KROOT" -name '*.ko.zst' | wc -l)
[ "$ZST" -eq 0 ] || die "$ZST modulos ainda comprimidos"
printf '  \033[1;32mOK\033[0m    %-16s %s arquivos .ko\n' "total" "$(find "$KROOT" -name '*.ko' | wc -l)"

( cd "$IR" && find . -print0 | cpio --null -o -H newc --quiet | gzip -9 ) > "$WORK/initrd.img"
ok "initramfs: $(du -h "$WORK/initrd.img" | cut -f1)"

# ============================================================ 4/8
log "4/8" "Criando imagem ($IMG_SIZE)"
mkdir -p "$OUTDIR"
rm -f "$IMG"
truncate -s "$IMG_SIZE" "$IMG"
parted -s "$IMG" mklabel msdos
parted -s "$IMG" mkpart primary fat32 1MiB 100%
parted -s "$IMG" set 1 boot on

LOOP="$(losetup --find --show --partscan "$IMG")"
MNT="$WORK/mnt"
cleanup() {
  mountpoint -q "$MNT" 2>/dev/null && umount "$MNT" 2>/dev/null || true
  losetup -d "$LOOP" 2>/dev/null || true
}
trap cleanup EXIT
PART="${LOOP}p1"
[[ -b "$PART" ]] || die "particao $PART nao apareceu"
ok "loop: $LOOP"

# ============================================================ 5/8
log "5/8" "Formatando FAT32 ($VOL_LABEL)"
mkfs.vfat -F 32 -n "$VOL_LABEL" "$PART" >/dev/null
mkdir -p "$MNT"
mount "$PART" "$MNT"
ok "FAT32 montado"

# ============================================================ 6/8
log "6/8" "Copiando arquivos"
mkdir -p "$MNT/boot" "$MNT/agent" "$MNT/coletas"
cp "$VMLINUZ"         "$MNT/boot/vmlinuz"
cp "$WORK/initrd.img" "$MNT/boot/initrd.img"
cp "$WORK/collect"    "$MNT/agent/collect"
chmod +x "$MNT/agent/collect"
[ -f "$SCRIPT_DIR/config.env.example" ] && cp "$SCRIPT_DIR/config.env.example" "$MNT/config.env"
ok "arquivos copiados"

# ============================================================ 7/8
log "7/8" "Instalando GRUB"
grub-install --target=x86_64-efi \
  --efi-directory="$MNT" \
  --boot-directory="$MNT/boot" \
  --removable --no-nvram --recheck >/dev/null 2>&1 \
  || die "grub-install UEFI falhou"

grub-install --target=i386-pc \
  --boot-directory="$MNT/boot" \
  --recheck "$LOOP" >/dev/null 2>&1 \
  || warn "grub-install BIOS falhou — so boota em UEFI"

[[ -f "$MNT/EFI/BOOT/BOOTX64.EFI" ]] || die "BOOTX64.EFI nao foi gerado"

GFX=0
if [ -f /usr/share/grub/unicode.pf2 ]; then
  mkdir -p "$MNT/boot/grub/fonts"
  cp /usr/share/grub/unicode.pf2 "$MNT/boot/grub/fonts/"
  if [ -f "$SCRIPT_DIR/logo.png" ]; then
    cp "$SCRIPT_DIR/logo.png" "$MNT/boot/splash.png"
  fi
  GFX=1
else
  warn "unicode.pf2 ausente — menu do GRUB fica em modo texto"
fi

if [ "$GFX" = 1 ]; then
  PREAMBLE='insmod png
insmod gfxterm
set gfxmode=auto
terminal_output gfxterm
loadfont /boot/grub/fonts/unicode.pf2
background_image /boot/splash.png'
else
  PREAMBLE=''
fi

{
  echo "set timeout=8"
  echo "set default=0"
  echo "$PREAMBLE"
cat > "$MNT/boot/grub/grub.cfg" <<'EOF'
set timeout=8
set timeout_style=menu
set default=0

insmod part_msdos
insmod fat
insmod search_label
insmod all_video
insmod png
insmod jpeg
insmod gfxterm
insmod gfxterm_background
insmod gfxmenu

loadfont /boot/grub/fonts/unicode.pf2

# Teto de resolucao: e o que mantem o glifo grande.
# Ordem do mais legivel para o menos legivel.
set gfxmode=1280x800,1280x720,1024x768,auto
set gfxpayload=keep

terminal_output gfxterm
background_image /boot/splash.png

set color_normal=white/black
set color_highlight=black/light-gray

# --- fonte automatica ---
# O gfxterm define gfxwidth com a largura real que o firmware entregou.
# Abaixo de 800px, a fonte grande nao cabe; acima, a de 16px e a correta.
if [ -z "$gfxwidth" ]; then set gfxwidth=1024; fi
if [ "$gfxwidth" -le 800 ]; then
  set autofont=fbcon=font:VGA8x16
else
  set autofont=fbcon=font:TER16x32
endif

menuentry "LogiTecno Inventory (automatico)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 quiet loglevel=3 consoleblank=0 $autofont
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (letra grande)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 quiet loglevel=3 consoleblank=0 fbcon=font:TER16x32
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (letra normal)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 quiet loglevel=3 consoleblank=0 fbcon=font:VGA8x16
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (diagnostico)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 loglevel=7 consoleblank=0 fbcon=font:VGA8x16
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (sem framebuffer)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 quiet loglevel=3 consoleblank=0 fbcon=font:VGA8x16 nomodeset
    initrd /boot/initrd.img
}
EOF
} > "$MNT/boot/grub/grub.cfg"

ok "GRUB instalado"

sync
umount "$MNT"
losetup -d "$LOOP"
trap - EXIT

# ============================================================ 8/8
log "8/8" "Pronto"
cat <<EOF

============================================================
  BUILD CONCLUIDO
============================================================
  Imagem: $IMG ($(du -h "$IMG" | cut -f1 | tr -d '\n') usados)

  Testar BIOS:  sudo ./build/test-qemu.sh bios
  Testar UEFI:  sudo ./build/test-qemu.sh uefi
  Testar GTK:   sudo ./build/test-qemu.sh gtk
  Gravar:       sudo ./build/flash-usb.sh /dev/sdX

============================================================
EOF