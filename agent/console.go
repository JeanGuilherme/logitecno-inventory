package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	cReset = "\033[0m"
	cBold  = "\033[1m"
	cRed   = "\033[1;31m"
	cGreen = "\033[1;32m"
	cYellow = "\033[1;33m"
	cGray  = "\033[0;90m"
	cWhite = "\033[1;37m"
	cCyan  = "\033[1;36m"
)

func printBanner(cfg Config) {
	fmt.Printf("\n%s%s", cCyan, cBold)
	fmt.Println("============================================================")
	fmt.Println("  LogiTecno Inventory — Coleta de Hardware")
	fmt.Println("============================================================")
	fmt.Printf("%s", cReset)
	if cfg.LoteID != "" {
		fmt.Printf("  Lote: %s\n", cfg.LoteID)
	}
	fmt.Println()
}

func printInventory(inv Inventory) {
	fmt.Printf("\n%s  HARDWARE%s\n", cWhite, cReset)
	fmt.Printf("%s  ----------------------------------------%s\n", cGray, cReset)

	linha := func(label string, ok bool, val string) {
		if ok {
			fmt.Printf("  %s[OK]%s  %-12s %s\n", cGreen, cReset, label, val)
		} else {
			fmt.Printf("  %s[--]%s  %-12s %s\n", cRed, cReset, label, val)
		}
	}

	linha("Serial", inv.Serial != "", orDash(inv.Serial))
	linha("Fabricante", inv.Manufacturer != "", orDash(inv.Manufacturer))
	linha("Modelo", inv.Model != "", orDash(inv.Model))
	linha("Chassi", inv.ChassisType != "", orDash(inv.ChassisType))
	linha("Firmware", inv.FirmwareType != "", inv.FirmwareType)
	linha("CPU", inv.CPU != "", truncate(inv.CPU, 44))
	linha("RAM", inv.RAMBytes > 0, formatBytes(inv.RAMBytes))
	linha("Discos", len(inv.Disks) > 0, fmt.Sprintf("%d", len(inv.Disks)))
	linha("MACs", len(inv.MACs) > 0, fmt.Sprintf("%d", len(inv.MACs)))

	if inv.RAMSlotsTotal > 0 {
		fmt.Printf("        Slots RAM: %d total, %d livre(s)\n", inv.RAMSlotsTotal, inv.RAMSlotsFree)
	}

	for _, d := range inv.Disks {
		fmt.Printf("        Disco %-6s %-8s %-10s %s\n", d.Name, d.Type, formatBytes(d.SizeBytes), truncate(d.Model, 28))
	}
}

func printFooter(inv Inventory, sent bool, cfg Config) {
	fmt.Printf("\n%s  RESULTADO%s\n", cWhite, cReset)
	fmt.Printf("%s  ----------------------------------------%s\n", cGray, cReset)

	status := "GRAVADO NO PENDRIVE"
	if sent {
		status = "GRAVADO + ENVIADO"
	}
	fmt.Printf("  %s%s%s\n", cGreen, status, cReset)
	fmt.Printf("  Serial:  %s\n", orDash(inv.Serial))
	fmt.Printf("  Arquivo: %s\n", queuePath())
	fmt.Printf("  Hora:    %s\n", inv.CollectedAt.Local().Format("02/01/2006 15:04:05"))

	if len(inv.Errors) > 0 {
		fmt.Printf("\n%s  AVISOS%s\n", cYellow, cReset)
		for _, e := range inv.Errors {
			fmt.Printf("  %s- %s%s\n", cYellow, e, cReset)
		}
	}
	fmt.Println()
}

func printOk(msg string)   { fmt.Printf("  %sOK%s  %s\n", cGreen, cReset, msg) }
func printInfo(msg string) { fmt.Printf("  %s--%s  %s\n", cGray, cReset, msg) }
func printWarn(msg string) { fmt.Printf("  %s!!%s  %s\n", cYellow, cReset, msg) }
func printErro(msg string) { fmt.Printf("  %sXX%s  %s\n", cRed, cReset, msg) }

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < 4 {
		return s[:n]
	}
	return s[:n-3] + "..."
}

func formatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

var _ = time.Now
var _ = strings.TrimSpace