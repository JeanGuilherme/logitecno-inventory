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

func memoriaTexto(r Resumo) string {
	if r.MemoriaProvisoria {
		if r.MemoriaMedidaGB > 0 {
			return fmt.Sprintf("TESTE — %d GB nao conta", r.MemoriaMedidaGB)
		}
		return "TESTE — nao conta"
	}
	if r.MemoriaGB <= 0 {
		return "nao detectada"
	}
	return fmt.Sprintf("%d GB", r.MemoriaGB)
}

func linhaBateria(present bool, saude, ciclos int) string {
	if !present {
		return "nao tem"
	}
	if saude <= 0 {
		return "sim — saude nao informada"
	}
	s := fmt.Sprintf("sim — saude %d%%", saude)
	if ciclos > 0 {
		s += fmt.Sprintf(" (%d ciclos)", ciclos)
	}
	return s
}

func linhaDisco(temHD bool, discos, hdGB int, tipo string, totalGB int) string {
	if !temHD {
		return "SEM HD"
	}
	if discos == 1 {
		if tipo == "" {
			tipo = "DISCO"
		}
		if hdGB <= 0 {
			return tipo + " sem tamanho"
		}
		return tipo + " " + rotuloGB(hdGB)
	}
	if totalGB <= 0 {
		return fmt.Sprintf("%d discos", discos)
	}
	return fmt.Sprintf("%d discos, %s", discos, rotuloGB(totalGB))
}

func rotuloGB(gb int) string {
	if gb >= 1000 {
		return fmt.Sprintf("%.1f TB", float64(gb)/1000)
	}
	return fmt.Sprintf("%d GB", gb)
}

func textoBIOSValor(v string) string {
	switch v {
	case "sim":
		return "SIM"
	case "nao":
		return "nao"
	case "nao_sei":
		return "NAO VERIFICADO"
	}
	return "-"
}