#!/usr/bin/env bash
#
# LogiTecno Inventory — gera usb.img (disco cru, 1 particao FAT32, GRUB UEFI+BIOS)
# Kernel + initramfs proprio (busybox) + agente Go estatico + dmidecode.
#
# Uso: sudo -E env "PATH=$PATH" ./build-usb.sh
# Saida: ../iso/logitecno-usb.img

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
die()  { printf '\n\033[1;31mERRO:\033[0m %s\n' "$1" >&2; printf 'Log completo: %s\n' "$LOG" >&2; exit 1; }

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
file "$BUSYBOX" | grep -q "statically linked" || die "$BUSYBOX nao e estatico. Instale busybox-static"
ok "busybox: $BUSYBOX"

KREL="$(uname -r)"
VMLINUZ="/boot/vmlinuz-$KREL"
MODDIR="/lib/modules/$KREL"
[[ -f "$VMLINUZ" ]] || die "$VMLINUZ nao existe. Instale linux-image-$KREL"
[[ -d "$MODDIR" ]]  || die "$MODDIR nao existe"
ok "kernel: $VMLINUZ"

[[ -f "$PROJECT_ROOT/agent/go.mod" ]] || die "agent/go.mod ausente"

mkdir -p "$WORK"

log "1b" "Modulos de console no host (diagnostico)"
for m in fbcon simpledrm efifb vesafb drm drm_kms_helper usbhid atkbd; do
  arq=$(find "$MODDIR/kernel" -name "$m.ko*" -print -quit 2>/dev/null || true)
  if [ -n "$arq" ]; then
    printf '  %-16s modulo (%s)\n' "$m" "${arq#"$MODDIR/"}"
  elif grep -qE "/${m}\.ko" "$MODDIR/modules.builtin" 2>/dev/null; then
    printf '  %-16s EMBUTIDO (=y)\n' "$m"
  else
    printf '  %-16s AUSENTE\n' "$m"
  fi
done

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
[[ -n "$GO_BIN" ]] || die "'go' nao encontrado. Rode: sudo -E env \"PATH=\$PATH\" ./build/build-usb.sh"
ok "go: $GO_BIN"

export GOCACHE="$WORK/gocache"
export GOMODCACHE="$WORK/gomodcache"

if [[ "${SKIP_BUILD:-0}" == "1" && -x "$WORK/collect" ]]; then
  ok "reutilizando binario existente (SKIP_BUILD=1)"
else
  ( cd "$PROJECT_ROOT/agent" && CGO_ENABLED=0 GOOS=linux "$GO_BIN" build \
      -trimpath -ldflags="-s -w" -o "$WORK/collect" . ) || die "falha ao compilar o agente"
fi

file "$WORK/collect" | grep -q "statically linked" || die "binario nao e estatico"
ok "agente: $(du -h "$WORK/collect" | cut -f1)"

# ============================================================ 3/8
log "3/8" "Montando initramfs (busybox + dmidecode + modulos + agente)"

rm -rf "$WORK/initramfs"
IR="$WORK/initramfs"
KROOT="$IR/lib/modules/$KREL"
mkdir -p "$IR"/{bin,sbin,proc,sys,dev,mnt,tmp,usr/bin} "$KROOT"

cp "$BUSYBOX"  "$IR/bin/busybox"; chmod 755 "$IR/bin/busybox"
cp "$SCRIPT_DIR/init" "$IR/init"; chmod 755 "$IR/init"
mkdir -p "$IR/agent"
cp "$WORK/collect" "$IR/agent/collect"; chmod 755 "$IR/agent/collect"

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

nome_de_path() {
  local b; b=$(basename "$1")
  printf '%s' "${b%%.ko*}"
}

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

for m in fat vfat nls_cp437 nls_iso8859-1 nls_utf8 \
         usbcore xhci-hcd xhci-pci ehci-pci ohci-pci uhci-hcd \
         scsi_mod sd_mod usb-storage uas libata libahci ahci \
         nvme-core nvme virtio virtio_ring virtio_pci virtio_blk \
         usbhid hid hid-generic i8042 serio atkbd \
         drm drm_kms_helper drm_shmem_helper drm_fbdev_shmem simpledrm \
         fb fbcon softcursor bitblit font \
         drm drm_kms_helper simpledrm efifb vesafb fbcon dmi-sysfs; do
  copia_modulo "$m"
done

for m in e1000 e1000e igb r8169 tg3 alx ixgbe virtio_net; do
  copia_modulo "$m"
done

for f in modules.builtin modules.builtin.modinfo modules.order; do
  [ -f "$MODDIR/$f" ] && cp "$MODDIR/$f" "$KROOT/$f" 2>/dev/null || true
done

find "$KROOT" -name '*.ko.zst' -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done
find "$KROOT" -name '*.ko.xz'  -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done
find "$KROOT" -name '*.ko.gz'  -print0 | while IFS= read -r -d '' f; do descomprimir "$f"; done

depmod -b "$IR" "$KREL" 2>/dev/null || warn "depmod falhou"

ok "modulos copiados: $MODS_OK (+ dependencias)"
[ -n "$MODS_AUSENTES" ] && warn "inexistentes no host:$MODS_AUSENTES"

tem_mod() {
  [ -n "$(find "$KROOT" -name "${1}.ko" -print -quit 2>/dev/null)" ] && return 0
  grep -qE "/${1}\.ko" "$KROOT/modules.builtin" 2>/dev/null && return 0
  return 1
}

log "3b" "Verificacao de modulos criticos"
FALTA=""
for m in fat vfat usb-storage sd_mod ahci nvme usbhid atkbd; do
  if tem_mod "$m"; then
    printf '  \033[1;32mOK\033[0m    %-14s\n' "$m"
  else
    printf '  \033[1;31mFALTA\033[0m %-14s\n' "$m"
    FALTA="$FALTA $m"
  fi
done
[ -z "$FALTA" ] || die "ausentes no kernel do host:$FALTA"

log "3c" "Console de video (informativo, nao bloqueia)"
CFG="/boot/config-$KREL"
FB_STATUS="ausente"
if [ -f "$KROOT/lib/modules/$KREL/modules.builtin" ] && tem_mod fbcon; then
  FB_STATUS="modulo"
elif [ -f "$CFG" ] && grep -q '^CONFIG_FRAMEBUFFER_CONSOLE=y' "$CFG"; then
  FB_STATUS="embutido (=y)"
fi
printf '  fbcon:            %s\n' "$FB_STATUS"

VIDEO=0
for m in simpledrm efifb vesafb; do
  tem_mod "$m" && VIDEO=$((VIDEO + 1))
done
printf '  framebuffer base: %s driver(s)\n' "$VIDEO"

if [ "$FB_STATUS" = "ausente" ]; then
  warn "sem fbcon — a maquina roda headless, sem console na tela"
fi
if [ "$VIDEO" -eq 0 ]; then
  warn "sem driver de framebuffer — tela ficara preta mesmo com fbcon"
fi

# ============================================================ 4/8
log "4/8" "Criando imagem de disco ($IMG_SIZE)"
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
ok "FAT32 criado"

mkdir -p "$MNT"
mount "$PART" "$MNT"

# ============================================================ 6/8
log "6/8" "Copiando kernel, initramfs e agente"
mkdir -p "$MNT/boot" "$MNT/agent" "$MNT/coletas"
cp "$VMLINUZ"         "$MNT/boot/vmlinuz"
cp "$WORK/initrd.img" "$MNT/boot/initrd.img"
cp "$WORK/collect"    "$MNT/agent/collect"
chmod +x "$MNT/agent/collect"
[ -f "$SCRIPT_DIR/config.env.example" ] && cp "$SCRIPT_DIR/config.env.example" "$MNT/config.env"
ok "arquivos copiados"

# ============================================================ 7/8
log "7/8" "Instalando GRUB (UEFI + BIOS)"
grub-install --target=x86_64-efi \
  --efi-directory="$MNT" \
  --boot-directory="$MNT/boot" \
  --removable --no-nvram --recheck >/dev/null 2>&1 \
  || die "grub-install UEFI falhou"

grub-install --target=i386-pc \
  --boot-directory="$MNT/boot" \
  --recheck "$LOOP" >/dev/null 2>&1 \
  || warn "grub-install BIOS falhou — so vai bootar em UEFI"

[[ -f "$MNT/EFI/BOOT/BOOTX64.EFI" ]] || die "BOOTX64.EFI nao foi gerado"

cat > "$MNT/boot/grub/grub.cfg" <<'EOF'
set timeout=5
set default=0

insmod all_video
insmod fat
insmod search_label

menuentry "LogiTecno Inventory" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=ttyS0 console=tty0 loglevel=7
    initrd /boot/initrd.img
}

menuentry "LogiTecno Inventory (BIOS antigo / sem framebuffer)" {
    search --no-floppy --set=root --label LOGITECNO
    linux /boot/vmlinuz rdinit=/init console=ttyS0 console=tty0 loglevel=7 nomodeset vga=792 video=vesafb:mtrr:3,ywrap
    initrd /boot/initrd.img
}
EOF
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
  Imagem: $IMG ($(du -h "$IMG" | cut -f1))

  Testar BIOS:  sudo ./test-qemu.sh bios
  Testar UEFI:  sudo ./test-qemu.sh uefi
  Testar video: sudo ./test-qemu.sh curses
  Gravar:       sudo ./flash-usb.sh /dev/sdX

============================================================
EOF