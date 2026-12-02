#!/usr/bin/env bash
# Testa a imagem no QEMU.
# Uso: sudo ./test-qemu.sh [bios|uefi|gtk|serial]
#
# bios/uefi -> -display curses: mostra o tty0, que e o canal real da maquina.
#              Sair do curses do QEMU: Ctrl+A e depois X.
# gtk       -> janela grafica (precisa de X/Wayland).
# serial    -> -display none -serial stdio. NAO mostra o que o agente
#              imprime em /dev/tty0. Serve so para ver mensagens do kernel.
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
  -netdev user,id=net0
  -device e1000,netdev=net0
  -no-reboot
)

case "$MODE" in
  bios)
    ARGS+=(-display curses)
    ;;
  uefi)
    OVMF=""
    for c in /usr/share/OVMF/OVMF_CODE_4M.fd /usr/share/OVMF/OVMF_CODE.fd /usr/share/ovmf/OVMF.fd; do
      [[ -f "$c" ]] && OVMF="$c" && break
    done
    [[ -n "$OVMF" ]] || { echo "ERRO: OVMF ausente. apt install ovmf"; exit 1; }
    ARGS+=(-drive "if=pflash,format=raw,readonly=on,file=$OVMF" -display curses)
    ;;
  gtk)
    ARGS+=(-display gtk)
    ;;
  serial)
    ARGS+=(-display none -serial stdio)
    ;;
  *)
    echo "Uso: $0 [bios|uefi|gtk|serial]"; exit 1
    ;;
esac

echo "=== QEMU ($MODE) ==="
exec qemu-system-x86_64 "${ARGS[@]}"