package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Battery e o que o firmware/EC expoe. health_percent e o numero que o
// CONTROLADOR calcula — nao e teste de carga nem autonomia real.
type Battery struct {
	Present       bool    `json:"present"`
	Name          string  `json:"name,omitempty"`
	Status        string  `json:"status,omitempty"`
	ChargePercent int     `json:"charge_percent"`
	HealthPercent int     `json:"health_percent"` // 0 = nao informado
	HealthRaw     float64 `json:"health_raw_percent,omitempty"`
	HealthSource  string  `json:"health_source,omitempty"`
	DesignWh      float64 `json:"design_wh,omitempty"`
	FullWh        float64 `json:"full_wh,omitempty"`
	Cycles        int     `json:"cycles,omitempty"`
	Manufacturer  string  `json:"manufacturer,omitempty"`
	ModelName     string  `json:"model_name,omitempty"`
}

func lerSys(caminho string) string {
	b, err := os.ReadFile(caminho)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func lerSysInt(caminho string) int64 {
	n, err := strconv.ParseInt(lerSys(caminho), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// coletarBateria escolhe uma bateria entre as presentes. Notebook com duas
// baterias (bridge + interna) e raro, mas existe: fica a de maior capacidade.
func coletarBateria() Battery {
	var escolhida Battery

	dirs, _ := filepath.Glob("/sys/class/power_supply/*")
	for _, dir := range dirs {
		if !strings.EqualFold(lerSys(filepath.Join(dir, "type")), "Battery") {
			continue
		}
		if lerSys(filepath.Join(dir, "present")) == "0" {
			continue
		}
		b := lerBateria(dir)
		if !escolhida.Present || b.FullWh > escolhida.FullWh {
			escolhida = b
		}
	}
	return escolhida
}

func lerBateria(dir string) Battery {
	b := Battery{Present: true, Name: filepath.Base(dir)}

	b.Status = lerSys(filepath.Join(dir, "status"))
	b.Manufacturer = lerSys(filepath.Join(dir, "manufacturer"))
	b.ModelName = lerSys(filepath.Join(dir, "model_name"))
	b.Cycles = int(lerSysInt(filepath.Join(dir, "cycle_count")))
	b.ChargePercent = int(lerSysInt(filepath.Join(dir, "capacity")))

	ef := lerSysInt(filepath.Join(dir, "energy_full"))
	efd := lerSysInt(filepath.Join(dir, "energy_full_design"))
	cf := lerSysInt(filepath.Join(dir, "charge_full"))
	cfd := lerSysInt(filepath.Join(dir, "charge_full_design"))
	vmin := lerSysInt(filepath.Join(dir, "voltage_min_design"))

	switch {
	case ef > 0 && efd > 0:
		// energy_* esta em microWh.
		b.FullWh = float64(ef) / 1e6
		b.DesignWh = float64(efd) / 1e6
		b.HealthRaw = float64(ef) / float64(efd) * 100
		b.HealthSource = "energy"
	case cf > 0 && cfd > 0:
		// charge_* esta em microAh; para Wh precisa da tensao minima.
		if vmin > 0 {
			b.FullWh = float64(cf) * float64(vmin) / 1e12
			b.DesignWh = float64(cfd) * float64(vmin) / 1e12
		}
		b.HealthRaw = float64(cf) / float64(cfd) * 100
		b.HealthSource = "charge"
	}

	// Alguns drivers expoem "health" numerico direto. Usa se a conta falhou.
	if b.HealthRaw <= 0 {
		if h := lerSysInt(filepath.Join(dir, "health")); h > 0 && h <= 100 {
			b.HealthRaw = float64(h)
			b.HealthSource = "driver"
		}
	}

	if b.HealthRaw > 0 {
		h := int(b.HealthRaw + 0.5)
		if h > 100 {
			h = 100
		}
		if h < 1 {
			h = 1
		}
		b.HealthPercent = h
	}
	if b.HealthSource == "" {
		b.HealthSource = "nenhum"
	}
	return b
}

// textoBateria resume em uma linha. "nao tem" e "nao informado" sao
// respostas diferentes e nao podem virar a mesma coisa na tela.
func textoBateria(inv Inventory) string {
	b := inv.Battery
	if !b.Present {
		return "nao tem"
	}
	if b.HealthPercent > 0 {
		s := fmt.Sprintf("sim — saude %d%%", b.HealthPercent)
		if b.Cycles > 0 {
			s += fmt.Sprintf(" (%d ciclos)", b.Cycles)
		}
		return s
	}
	return "sim — saude nao informada"
}

// textoDisco mostra presenca e capacidade. Usa decimal (= o que esta na
// etiqueta do fabricante), nao binario, para nao brigar com a planilha.
func textoDisco(inv Inventory) string {
	if len(inv.Disks) == 0 {
		return "SEM HD"
	}
	if len(inv.Disks) == 1 {
		d := inv.Disks[0]
		tipo := strings.ToUpper(d.Type)
		if tipo == "" {
			tipo = "DISCO"
		}
		return tipo + " " + formatarGB(d.SizeBytes)
	}
	total := uint64(0)
	for _, d := range inv.Disks {
		total += d.SizeBytes
	}
	return fmt.Sprintf("%d discos, %s", len(inv.Disks), formatarGB(total))
}

// formatarGB segue a convencao comercial: 1 GB = 1e9 bytes.
// Disco de 500 GB aparece como 500 GB, e nao 465 GB.
func formatarGB(b uint64) string {
	if b == 0 {
		return "sem tamanho"
	}
	if b >= 1_000_000_000_000 {
		return fmt.Sprintf("%.1f TB", float64(b)/1e12)
	}
	return fmt.Sprintf("%.0f GB", float64(b)/1e9)
}