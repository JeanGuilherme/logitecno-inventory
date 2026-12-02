#!/usr/bin/env bash
#
# LogiTecno Inventory — gera usb.img (disco cru, 1 particao FAT32, GRUB UEFI+BIOS)
#
# Nao e ISO. Nao e casper. Nao e squashfs.
# Kernel + initramfs proprio (busybox) + agente Go estatico.
#
# Uso: sudo ./build-usb.sh
# Saida: ../iso/logitecno-usb.img

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"
WORK="$SCRIPT_DIR/work"
OUTDIR="$PROJECT_ROOT/iso"
IMG="$OUTDIR/logitecno-usb.img"
LOGDIR="$SCRIPT_DIR/logs"
mkdir -p "$LOGDIR"
LOG="$LOGDIR/build-$(date +%Y%m%d-%H%M%S).log"
exec > >(tee -a "$LOG") 2>&1
echo "Log: $LOG"

IMG_SIZE="${IMG_SIZE:-2G}"
VOL_LABEL="LOGITECNO"

log()  { printf '\n\033[1;36m[%s]\033[0m %s\n' "$1" "$2"; }
ok()   { printf '  \033[1;32mOK\033[0m %s\n' "$1"; }
warn() { printf '  \033[1;33mAVISO\033[0m %s\n' "$1"; }
die()  { printf '\n\033[1;31mERRO:\033[0m %s\n' "$1" >&2; printf 'Log completo: %s\n' "${LOG:-/dev/stdout}" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "execute com sudo: sudo ./build-usb.sh"

require() { command -v "$1" >/dev/null 2>&1 || die "'$1' nao encontrado. Instale: $2"; }


log "1/8" "Verificando pre-requisitos"
require parted      "apt install parted"
require mkfs.vfat   "apt install dosfstools"
require losetup     "apt install util-linux"
require grub-install "apt install grub-pc-bin grub-efi-amd64-bin"
require cpio        "apt install cpio"
require depmod      "apt install kmod"
require unzstd      "apt install zstd"
require file        "apt install file"
require ldd         "apt install libc-bin"
[[ -x /bin/busybox ]] || [[ -x /usr/bin/busybox ]] || die "busybox estatico ausente. Instale: apt install busybox-static"

mkdir -p "$WORK"

BUSYBOX="$(command -v busybox)"
file "$BUSYBOX" | grep -q "statically linked" || die "$BUSYBOX nao e estatico. Instale busybox-static"
ok "busybox: $BUSYBOX"

KREL="$(uname -r)"
VMLINUZ="/boot/vmlinuz-$KREL"
MODDIR="/lib/modules/$KREL"
[[ -f "$VMLINUZ" ]] || die "$VMLINUZ nao existe. Instale linux-image-$KREL"
[[ -d "$MODDIR" ]] || die "$MODDIR nao existe"
ok "kernel: $VMLINUZ"

[[ -f "$PROJECT_ROOT/agent/go.mod" ]] || die "agent/go.mod ausente"

log "2/8" "Compilando agente estatico"

# sudo nao herda o PATH do usuario: go em /usr/local/go/bin, /snap/bin
# ou ~/go/bin nao aparece. Resolve o binario explicitamente.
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
[[ -n "$GO_BIN" ]] || die "'go' nao encontrado. Rode: sudo -E env \"PATH=\$PATH\" ./build/build-usb.sh"
ok "go: $GO_BIN"

# Cache isolado: root nao deve escrever no cache do usuario
export GOCACHE="$WORK/gocache"
export GOMODCACHE="$WORK/gomodcache"

if [[ "${SKIP_BUILD:-0}" == "1" && -x "$WORK/collect" ]]; then
  ok "reutilizando binario existente (SKIP_BUILD=1)"
else
  ( cd "$PROJECT_ROOT/agent" && CGO_ENABLED=0 GOOS=linux "$GO_BIN" build \
      -trimpath -ldflags="-s -w" -o "$WORK/collect" . ) \
    || die "falha ao compilar o agente"
fi

file "$WORK/collect" | grep -q "statically linked" || die "binario nao e estatico"
ok "agente: $(du -h "$WORK/collect" | cut -f1)"

log "3/8" "Montando initramfs (busybox + dmidecode + modulos + agente)"
rm -rf "$WORK/initramfs"
IR="$WORK/initramfs"
mkdir -p "$IR"/{bin,sbin,proc,sys,dev,mnt,tmp,usr/bin}
mkdir -p "$IR/lib/modules/$KREL"

cp "$BUSYBOX" "$IR/bin/busybox"; chmod 755 "$IR/bin/busybox"
cp "$SCRIPT_DIR/init" "$IR/init"; chmod 755 "$IR/init"
mkdir -p "$IR/agent"; cp "$WORK/collect" "$IR/agent/collect"; chmod 755 "$IR/agent/collect"

# dmidecode + bibliotecas dinamicas: sem ele nao ha modulos de RAM.
copiar_com_libs() {
  local bin="$1" destino="$2"
  [ -x "$bin" ] || return 1
  mkdir -p "$destino"
  cp -L "$bin" "$destino/"
  if file -L "$bin" | grep -q "dynamically linked"; then
    ldd "$bin" 2>/dev/null | grep -oE '/[^ ]+' | while IFS= read -r lib; do
      [ -f "$lib" ] || continue
      mkdir -p "$IR$(dirname "$lib")"
      cp -L "$lib" "$IR$lib"
    done
  fi
  return 0
}

DMIDECODE="$(command -v dmidecode || true)"
[[ -n "$DMIDECODE" ]] || die "dmidecode ausente no host. Instale: apt install dmidecode"
copiar_com_libs "$DMIDECODE" "$IR/usr/bin" || die "falha ao copiar dmidecode"
[[ -x "$IR/usr/bin/dmidecode" ]] || die "dmidecode nao entrou no initramfs"
ok "dmidecode: $(du -h "$IR/usr/bin/dmidecode" | cut -f1)"

KROOT="$IR/lib/modules/$KREL"

for sub in drivers/usb drivers/scsi drivers/ata drivers/block \
           drivers/nvme drivers/virtio drivers/firmware fs/fat fs/nls lib \
           drivers/net/ethernet/intel/e1000e \
           drivers/net/ethernet/intel/e1000 \
           drivers/net/ethernet/intel/igb \
           drivers/net/ethernet/realtek \
           drivers/net/ethernet/broadcom \
           drivers/net/ethernet/atheros \
           drivers/net/phy \
           drivers/net/mii \
           drivers/net/mdio \
           drivers/net/virtio_net ; do
  src="$MODDIR/kernel/$sub"
  if [ -d "$src" ]; then
    mkdir -p "$KROOT/kernel/$sub"
    cp -a "$src/." "$KROOT/kernel/$sub/" 2>/dev/null || true
  elif compgen -G "${src}*" >/dev/null 2>&1; then
    mkdir -p "$KROOT/kernel/$(dirname "$sub")"
    cp -a "${src}"* "$KROOT/kernel/$(dirname "$sub")/" 2>/dev/null || true
  else
    warn "sem kernel/$sub no host"
  fi
done

for f in modules.builtin modules.builtin.modinfo modules.order; do
  [ -f "$MODDIR/$f" ] && cp "$MODDIR/$f" "$KROOT/$f" 2>/dev/null || true
done

ZSTD_COUNT=$(find "$KROOT" -name '*.ko.zst' | wc -l)
if [ "$ZSTD_COUNT" -gt 0 ]; then
  find "$KROOT" -name '*.ko.zst' -print0 | while IFS= read -r -d '' f; do
    unzstd --rm -q "$f" 2>/dev/null || true
  done
  ok "descomprimidos $ZSTD_COUNT modulos (.ko.zst -> .ko)"
fi
# Modulos de console e teclado. Ubuntu entrega todos como .ko e sem eles
# o tty0 fica mudo e o teclado USB nao existe.
copiar_mod() {
  local nome="$1" cam
  cam=$(find "$MODDIR/kernel" -name "${nome}.ko*" -print -quit 2>/dev/null)
  [ -n "$cam" ] || return 0
  local rel="${cam#$MODDIR/}"
  mkdir -p "$IR/lib/modules/$KREL/$(dirname "$rel")"
  cp -a "$cam" "$IR/lib/modules/$KREL/$rel"
}

for m in fbcon simpledrm efifb vesafb drm drm_kms_helper \
         usbhid hid hid_generic i8042 serio atkbd; do
  copiar_mod "$m"
done

CONSOLE_OK=0
for m in fbcon simpledrm efifb; do
  find "$KROOT" -name "${m}.ko*" -print -quit | grep -q . && CONSOLE_OK=$((CONSOLE_OK + 1))
done
[[ "$CONSOLE_OK" -ge 2 ]] || die "modulos de console ausentes (fbcon/simpledrm/efifb)"
ok "console: $CONSOLE_OK modulos de video incluidos"

for m in usbhid hid_generic atkbd; do
  find "$KROOT" -name "${m}.ko*" -print -quit | grep -q . || warn "teclado $m ausente"
done

depmod -b "$IR" "$KREL" 2>/dev/null || warn "depmod falhou"

check_mod() {
  local base="$1"
  if [ -n "$(find "$KROOT" -name "${base}.ko" -print -quit)" ]; then
    printf '  \033[1;32mOK\033[0m    %-14s modulo\n' "$base"; return 0
  fi
  if grep -q "/${base}\.ko" "$KROOT/modules.builtin" 2>/dev/null; then
    printf '  \033[1;32mOK\033[0m    %-14s embutido (=y)\n' "$base"; return 0
  fi
  printf '  \033[1;31mFALTA\033[0m %-14s ausente\n' "$base"; return 1
}

FALHOU=0
for m in fat vfat usb-storage sd_mod ahci nvme; do check_mod "$m" || FALHOU=1; done
[ "$FALHOU" -eq 0 ] || die "kernel do host nao suporta subsistema obrigatorio"

# Rede e opcional: nao mata o build, mas avisa.
for m in e1000e r8169 igb tg3; do check_mod "$m" >/dev/null 2>&1 || warn "NIC $m nao incluida"; done

MODCOUNT=$(find "$KROOT" -name '*.ko' | wc -l)
ok "modulos: $MODCOUNT arquivos .ko"

( cd "$IR" && find . -print0 | cpio --null -o -H newc --quiet | gzip -9 ) > "$WORK/initrd.img"
ok "initramfs: $(du -h "$WORK/initrd.img" | cut -f1)"

log "4/8" "Criando imagem de disco ($IMG_SIZE)"
mkdir -p "$OUTDIR"
rm -f "$IMG"
truncate -s "$IMG_SIZE" "$IMG"

# Particao unica, comecando em 1MiB (espaco para o core.img do GRUB no MBR).
parted -s "$IMG" mklabel msdos
parted -s "$IMG" mkpart primary fat32 1MiB 100%
parted -s "$IMG" set 1 boot on

LOOP="$(losetup --find --show --partscan "$IMG")"
trap 'umount "$WORK/mnt" 2>/dev/null || true; losetup -d "$LOOP" 2>/dev/null || true' EXIT
PART="${LOOP}p1"
[[ -b "$PART" ]] || die "particao $PART nao apareceu"
ok "loop: $LOOP"

log "5/8" "Formatando FAT32 ($VOL_LABEL)"
mkfs.vfat -F 32 -n "$VOL_LABEL" "$PART" >/dev/null
ok "FAT32 criado"

mkdir -p "$WORK/mnt"
mount "$PART" "$WORK/mnt"
MNT="$WORK/mnt"

log "6/8" "Copiando kernel, initramfs e agente"
mkdir -p "$MNT/boot" "$MNT/agent" "$MNT/coletas"
cp "$VMLINUZ"        "$MNT/boot/vmlinuz"
cp "$WORK/initrd.img" "$MNT/boot/initrd.img"
cp "$WORK/collect"   "$MNT/agent/collect"
chmod +x "$MNT/agent/collect"

[[ -f "$SCRIPT_DIR/config.env.example" ]] && \
  cp "$SCRIPT_DIR/config.env.example" "$MNT/config.env"

ok "arquivos copiados"

log "7/8" "Instalando GRUB (UEFI + BIOS)"
grub-install --target=x86_64-efi \
  --efi-directory="$MNT" \
  --boot-directory="$MNT/boot" \
  --removable --no-nvram --recheck >/dev/null 2>&1 \
  || die "grub-install UEFI falhou"

grub-install --target=i386-pc \
  --boot-directory="$MNT/boot" \
  --recheck "$LOOP" >/dev/null 2>&1 \
  || warn "grub-install BIOS falhou — o pendrive so vai bootar em UEFI"

cat > "$MNT/boot/grub/grub.cfg" <<'EOF'
set timeout=3
set default=0

insmod all_video
insmod fat
insmod search_label
insmod search

menuentry "LogiTecno Inventory" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init nomodeset console=tty0 console=ttyS0 loglevel=4
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (diagnostico)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=tty0 console=ttyS0 loglevel=7 nomodeset
    initrd /boot/initrd.img
}


EOF

ok "GRUB instalado"

sync
umount "$MNT"
losetup -d "$LOOP"
trap - EXIT

log "8/8" "Pronto"
cat <<EOF

============================================================
  BUILD CONCLUIDO
============================================================
  Imagem: $IMG ($(du -h "$IMG" | cut -f1))

  Testar em BIOS (QEMU):
    sudo ./test-qemu.sh bios

  Testar em UEFI (QEMU):
    sudo ./test-qemu.sh uefi

  Gravar no pendrive:
    sudo ./flash-usb.sh /dev/sdX

============================================================
EOF