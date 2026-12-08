package main

import "strings"

// Resumo e a visao achatada do registro: um campo por informacao, com o
// tipo correto, pronta para importar em planilha sem recalcular nada.
//
// Regra que impede divergencia: a TELA le este struct, nao os campos
// originais. Um formatador, dois consumidores. Se a coleta mudar, muda
// um lugar so.
//
// Unidades (proposital, e a convencao do mercado):
//   memoria_gb -> binario (1024^3). 8 GiB aparece como 8.
//   hd_gb      -> decimal (1e9).    500 GB aparece como 500.
type Resumo struct {
	Versao int `json:"resumo_versao"`

	Lote       string `json:"lote,omitempty"`
	IDMSCM     string `json:"id_mscm,omitempty"`
	ProximoID  string `json:"proximo_id_mscm,omitempty"`
	Operador   string `json:"operador,omitempty"`
	Fornecedor string `json:"id_fornecedor,omitempty"`

	Fabricante string `json:"fabricante,omitempty"`
	Modelo     string `json:"modelo,omitempty"`
	Serial     string `json:"serial,omitempty"`
	Chassi     string `json:"chassi,omitempty"`
	Firmware   string `json:"firmware,omitempty"`
	CPU        string `json:"cpu,omitempty"`

	MemoriaGB         int  `json:"memoria_gb"`
	MemoriaProvisoria bool `json:"memoria_provisoria"`
	MemoriaMedidaGB   int  `json:"memoria_medida_gb,omitempty"`
	SlotsLivres       int  `json:"ram_slots_livres,omitempty"`

	TemHD        bool   `json:"tem_hd"`
	Discos       int    `json:"discos"`
	HDGB         int    `json:"hd_gb,omitempty"`
	HDTipo       string `json:"hd_tipo,omitempty"`
	DiscoGBTotal int    `json:"disco_gb_total,omitempty"`

	TemBateria    bool `json:"tem_bateria"`
	SaudeBateria  int  `json:"saude_bateria"`
	CiclosBateria int  `json:"ciclos_bateria,omitempty"`

	BIOSSenha string `json:"bios_senha,omitempty"`

	RedeOnline  bool `json:"rede_online"`
	IDDuplicado bool `json:"id_duplicado,omitempty"`
	Avisos      int  `json:"avisos"`
}

const versaoResumo = 1

// montarResumo roda DEPOIS da coleta e dos IDs, ANTES de gravar.
// O arquivo e o POST saem do mesmo objeto: o que esta na tela esta no JSON.
func montarResumo(inv *Inventory, proximo string, duplicado bool) Resumo {
	r := Resumo{
		Versao:            versaoResumo,
		Lote:              inv.Lote,
		IDMSCM:            inv.IDMSCM,
		ProximoID:         proximo,
		Operador:          inv.Operador,
		Fornecedor:        inv.IDFornecedor,
		Fabricante:        inv.Manufacturer,
		Modelo:            inv.Model,
		Serial:            inv.Serial,
		Chassi:            inv.ChassisType,
		Firmware:          inv.FirmwareType,
		CPU:               inv.CPU,
		MemoriaGB:         gbBinario(inv.RAMBytes),
		MemoriaProvisoria: inv.RAMProvisoria,
		SlotsLivres:       inv.RAMSlotsFree,
		BIOSSenha:         inv.BIOSPassword,
		TemBateria:        inv.Battery.Present,
		SaudeBateria:      inv.Battery.HealthPercent,
		CiclosBateria:     inv.Battery.Cycles,
		RedeOnline:        inv.Network.Online,
		IDDuplicado:       duplicado,
		Avisos:            len(inv.Errors),
	}

	if r.MemoriaProvisoria {
		r.MemoriaGB = 0
		r.SlotsLivres = 0
		r.MemoriaMedidaGB = gbBinario(inv.RAMBytesMedido)
	}

	if len(inv.Disks) > 0 {
		r.TemHD = true
		r.Discos = len(inv.Disks)
		r.HDGB = gbDecimal(inv.Disks[0].SizeBytes)
		r.HDTipo = strings.ToUpper(inv.Disks[0].Type)

		var total uint64
		for _, d := range inv.Disks {
			total += d.SizeBytes
		}
		r.DiscoGBTotal = gbDecimal(total)
	}

	return r
}

// gbBinario converte RAM: 8589934592 -> 8.
func gbBinario(b uint64) int {
	if b == 0 {
		return 0
	}
	return int((b + (1 << 29)) / (1 << 30))
}

// gbDecimal converte disco: 500107862016 -> 500, como esta na etiqueta.
func gbDecimal(b uint64) int {
	if b == 0 {
		return 0
	}
	return int((b + 500_000_000) / 1_000_000_000)
}