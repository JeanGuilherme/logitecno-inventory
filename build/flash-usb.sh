#!/usr/bin/env bash
# Grava a imagem no pendrive. Uso: sudo ./flash-usb.sh /dev/sdX
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
IMG="$(dirname "$SCRIPT_DIR")/iso/logitecno-usb.img"
DEV="${1:-}"

[[ -n "$DEV" ]] || { echo "Uso: sudo $0 /dev/sdX"; lsblk -d -o NAME,SIZE,MODEL,TRAN; exit 1; }
[[ -b "$DEV" ]] || { echo "ERRO: $DEV nao e dispositivo de bloco"; exit 1; }
[[ -f "$IMG" ]] || { echo "ERRO: $IMG nao existe"; exit 1; }

echo ""; lsblk "$DEV"; echo ""
echo "ATENCAO: TODOS OS DADOS EM $DEV SERAO APAGADOS."
read -p "Digite SIM para continuar: " C
[[ "$C" == "SIM" ]] || { echo "Cancelado."; exit 1; }

for p in "${DEV}"?*; do umount "$p" 2>/dev/null || true; done

dd if="$IMG" of="$DEV" bs=4M status=progress oflag=sync conv=fsync
sync
partprobe "$DEV" 2>/dev/null || true

echo ""
lsblk "$DEV" -o NAME,SIZE,FSTYPE,LABEL
echo ""
echo "Pendrive pronto. Boot: F12/F9/F2 na BIOS."