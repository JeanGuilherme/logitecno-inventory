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
require unxz        "apt install xz-utils"
require gunzip      "apt install gzip"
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
KROOT="$IR/lib/modules/$KREL"
mkdir -p "$IR"/{bin,sbin,proc,sys,dev,mnt,tmp,usr/bin} "$KROOT"

cp "$BUSYBOX" "$IR/bin/busybox"; chmod 755 "$IR/bin/busybox"
cp "$SCRIPT_DIR/init" "$IR/init"; chmod 755 "$IR/init"
mkdir -p "$IR/agent"; cp "$WORK/collect" "$IR/agent/collect"; chmod 755 "$IR/agent/collect"

# ---------- dmidecode + bibliotecas dinamicas ----------
DMIDECODE="$(command -v dmidecode || true)"
[[ -n "$DMIDECODE" ]] || die "dmidecode ausente. Instale: apt install dmidecode"
cp -L "$DMIDECODE" "$IR/usr/bin/dmidecode"; chmod 755 "$IR/usr/bin/dmidecode"
if file -L "$DMIDECODE" | grep -q "dynamically linked"; then
  while IFS= read -r lib; do
    [ -f "$lib" ] || continue
    mkdir -p "$IR$(dirname "$lib")"
    cp -L "$lib" "$IR$lib"
  done < <(ldd "$DMIDECODE" 2>/dev/null | grep -oE '/[^ ]+')
fi
ok "dmidecode: $(du -h "$IR/usr/bin/dmidecode" | cut -f1)"

# ---------- modulos ----------
descomprimir() {
  case "$1" in
    *.zst) unzstd --rm -q "$1" 2>/dev/null || true ;;
    *.xz)  unxz   --rm -q "$1" 2>/dev/null || true ;;
    *.gz)  gunzip    -q    "$1" 2>/dev/null || true ;;
  esac
}

nome_de_path() {
  local b; b=$(basename "$1"); printf '%s' "${b%%.ko*}"
}

MODS_OK=0
MODS_AUSENTES=""
JA_COPIADOS=" "

copia_modulo() {
  local nome="$1"
  case " $JA_COPIADOS " in *" $nome "*) return 0 ;; esac
  JA_COPIADOS="$JA_COPIADOS$nome "

  local arq
  arq=$(find "$MODDIR/kernel" -name "${nome}.ko*" -print -quit 2>/dev/null)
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

  # Dependencias declaradas no modules.dep do host, recursivo.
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

for m in fat vfat nls_cp437 nls_iso8859-1 nls_utf8 \
         usbcore xhci-hcd xhci-pci ehci-pci ohci-pci uhci-hcd \
         scsi_mod sd_mod usb-storage uas libata libahci ahci \
         nvme-core nvme virtio virtio_ring virtio_pci virtio_blk \
         usbhid hid hid-generic i8042 serio atkbd \
         drm drm_kms_helper simpledrm efifb vesafb fbcon \
         dmi-sysfs; do
  copia_modulo "$m"
done

# Rede e opcional: sem ela o agente grava local e segue.
for m in e1000 e1000e igb r8169 tg3 alx ixgbe virtio_net; do
  copia_modulo "$m"
done

for f in modules.builtin modules.builtin.modinfo modules.order; do
  [ -f "$MODDIR/$f" ] && cp "$MODDIR/$f" "$KROOT/$f" 2>/dev/null || true
done

# Rede de seguranca: nada comprimido pode sobrar.
find "$KROOT" -name '*.ko.zst' -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done
find "$KROOT" -name '*.ko.xz'  -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done

depmod -b "$IR" "$KREL" 2>/dev/null || warn "depmod falhou"

ok "modulos copiados: $MODS_OK (+ dependencias)"
[ -n "$MODS_AUSENTES" ] && warn "nao existem no host:$MODS_AUSENTES"

# ---------- verificacao ----------
tem_mod() {
  [ -n "$(find "$KROOT" -name "${1}.ko" -print -quit 2>/dev/null)" ] && return 0
  grep -qE "/${1}\.ko" "$KROOT/modules.builtin" 2>/dev/null && return 0
  return 1
}

FALTA=""
for m in fbcon fat vfat usb-storage sd_mod ahci nvme usbhid atkbd; do
  if tem_mod "$m"; then
    printf '  \033[1;32mOK\033[0m    %-14s\n' "$m"
  else
    printf '  \033[1;31mFALTA\033[0m %-14s\n' "$m"
    FALTA="$FALTA $m"
  fi
done

VIDEO=0
for m in simpledrm efifb vesafb simplefb; do tem_mod "$m" && VIDEO=1; done
if [ "$VIDEO" -eq 1 ]; then
  printf '  \033[1;32mOK\033[0m    %-14s\n' "framebuffer"
else
  printf '  \033[1;31mFALTA\033[0m %-14s\n' "framebuffer"
  FALTA="$FALTA framebuffer"
fi

[ -z "$FALTA" ] || die "ausentes no kernel do host:$FALTA"

ok "modulos finais: $(find "$KROOT" -name '*.ko' | wc -l) arquivos .ko"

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