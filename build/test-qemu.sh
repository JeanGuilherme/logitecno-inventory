#!/usr/bin/env bash
# Testa a imagem no QEMU. Uso: sudo ./test-qemu.sh [bios|uefi]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
IMG="$(dirname "$SCRIPT_DIR")/iso/logitecno-usb.img"
MODE="${1:-bios}"

[[ -f "$IMG" ]] || { echo "ERRO: $IMG nao existe. Rode ./build-usb.sh"; exit 1; }

ARGS=(
  -m 2048
  -device qemu-xhci
  -drive "file=$IMG,format=raw,if=none,id=stick"
  -device usb-storage,drive=stick
  -serial stdio
  -display none
  -no-reboot
)

case "$MODE" in
  uefi)
    OVMF=""
    for c in /usr/share/OVMF/OVMF_CODE_4M.fd /usr/share/OVMF/OVMF_CODE.fd /usr/share/ovmf/OVMF.fd; do
      [[ -f "$c" ]] && OVMF="$c" && break
    done
    [[ -n "$OVMF" ]] || { echo "ERRO: OVMF nao encontrado. apt install ovmf"; exit 1; }
    ARGS+=(-drive "if=pflash,format=raw,readonly=on,file=$OVMF")
    ;;
  bios)
    ;;
  gfx)
    ARGS+=(-device VGA -display gtk)
    ;;
  *)
    echo "Uso: $0 [bios|uefi]"; exit 1
    ;;
esac

echo "=== QEMU ($MODE) — Ctrl+A X para sair ==="
exec qemu-system-x86_64 "${ARGS[@]}"