package main

import (
	"fmt"

	qrcode "github.com/skip2/go-qrcode"
)

// buildQRPayload gera payload curto: o QR identifica a maquina, o JSON
// completo esta no queue.jsonl do pendrive.
func buildQRPayload(inv Inventory) string {
	serial := inv.Serial
	if serial == "" {
		serial = "SEM-SERIAL"
	}
	return fmt.Sprintf("LGT|%s|%s|%s",
		serial,
		inv.IDMSCM,
		inv.CollectedAt.Format("20060102T150405"),
	)
}

func maybeShowQR(inv Inventory) {
	qr, err := qrcode.New(buildQRPayload(inv), qrcode.Low)
	if err != nil {
		return
	}
	qr.DisableBorder = false
	fmt.Print(qr.ToSmallString(false))
}