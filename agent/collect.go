package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Disk struct {
	Name       string `json:"name"`
	Model      string `json:"model"`
	Serial     string `json:"serial"`
	SizeBytes  uint64 `json:"size_bytes"`
	Type       string `json:"type"`
	Rotational bool   `json:"rotational"`
	Transport  string `json:"transport"`
}

type MemoryModule struct {
	Slot         string `json:"slot"`
	SizeBytes    uint64 `json:"size_bytes"`
	Type         string `json:"type"`
	SpeedMHz     int    `json:"speed_mhz"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Serial       string `json:"serial,omitempty"`
}

type Inventory struct {
	SchemaVersion string    `json:"schema_version"`
	CollectedAt   time.Time `json:"collected_at"`

	Hostname string `json:"hostname"`

	Manufacturer   string `json:"manufacturer"`
	Model          string `json:"model"`
	ModelCode      string `json:"model_code,omitempty"`
	ProductVersion string `json:"product_version,omitempty"`
	Serial         string `json:"serial"`
	BoardSerial    string `json:"board_serial"`
	BoardName      string `json:"board_name"`

	ChassisType string `json:"chassis_type"`
	ChassisCode int    `json:"chassis_code"`

	BIOSVendor   string `json:"bios_vendor"`
	BIOSVersion  string `json:"bios_version"`
	BIOSDate     string `json:"bios_date"`
	FirmwareType string `json:"firmware_type"`

	CPU string `json:"cpu"`

	RAMBytes      uint64         `json:"ram_bytes"`
	RAMModules    []MemoryModule `json:"ram_modules"`
	RAMSlotsTotal int            `json:"ram_slots_total"`
	RAMSlotsFree  int            `json:"ram_slots_free"`
	Battery Battery `json:"battery"`

	Disks []Disk   `json:"disks"`
	MACs  []string `json:"macs"`
	Resumo Resumo `json:"resumo"`

	Lote         string `json:"lote,omitempty"`
	Operador string `json:"operador,omitempty"`
	IDMSCM       string `json:"id_mscm,omitempty"`
	IDFornecedor string `json:"id_fornecedor,omitempty"`

	Network NetStatus `json:"network"`
	Errors  []string  `json:"errors,omitempty"`
	
	// BIOS — senha
	BIOSPassword     string `json:"bios_password,omitempty"`        // sim | nao | nao_sei
	BIOSPasswordAuto string `json:"bios_password_smbios,omitempty"` // enabled/disabled/not_implemented/unknown
	BIOSPasswordSrc  string `json:"bios_password_source,omitempty"` // operador | smbios_type24

	// RAM — pente de teste
	RAMProvisoria  bool   `json:"ram_provisoria"`
	RAMBytesMedido uint64 `json:"ram_bytes_medido,omitempty"`
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readEuint(path string) uint64 {
	v, err := strconv.ParseUint(readFile(path), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

var valoresLixo = map[string]bool{
	"to be filled by o.e.m.": true,
	"to be filled":           true,
	"default string":         true,
	"system serial number":   true,
	"chassis serial number":  true,
	"base board serial number": true,
	"not specified":          true,
	"not applicable":         true,
	"unknown":                true,
	"none":                   true,
	"n/a":                    true,
	"na":                     true,
	"0123456789":             true,
	"1234567890":             true,
	"123456789":              true,
	"invalid":                true,
	"empty":                  true,
	"oem":                    true,
	"o.e.m.":                 true,
	"0":                      true,
	"-":                      true,
	"1.0":                    true,
	"1":                      true,
}

func valorValido(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return false
	}
	low := strings.ToLower(s)
	if valoresLixo[low] {
		return false
	}
	for _, bad := range []string{"to be filled", "default string", "not specified", "not applicable"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
}

func serialValido(s string) bool {
	if !valorValido(s) || len(strings.TrimSpace(s)) < 3 {
		return false
	}
	return true
}

// pareceCodigo identifica MTM de fabricante: só alfanumérico, sem espaço,
// com pelo menos um dígito. Ex: 20HRCTO1WW, P7-1234, 90BX00ABBR.
func pareceCodigo(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 4 || len(s) > 24 {
		return false
	}
	if strings.ContainsAny(s, " ") {
		return false
	}
	temDigito := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			temDigito = true
		case r >= 'A' && r <= 'Z':
		case r >= 'a' && r <= 'z':
		case r == '-':
		default:
			return false
		}
	}
	return temDigito
}

func collectInventory() Inventory {
	inv := Inventory{
		SchemaVersion: schemaVersion,
		CollectedAt:   time.Now().UTC(),
		MACs:          []string{},
		Disks:         []Disk{},
		RAMModules:    []MemoryModule{},
	}

	inv.Hostname, _ = os.Hostname()
	inv.Manufacturer = readFile("/sys/class/dmi/id/sys_vendor")

	nome := readFile("/sys/class/dmi/id/product_name")
	versao := readFile("/sys/class/dmi/id/product_version")
	inv.ProductVersion = versao

	// Lenovo e alguns OEMs colocam o MTM em product_name e o nome
	// comercial em product_version. Preferimos o nome legivel.
	switch {
	case pareceCodigo(nome) && valorValido(versao) && !pareceCodigo(versao):
		inv.Model = versao
		inv.ModelCode = nome
	case valorValido(nome):
		inv.Model = nome
		inv.ModelCode = nome
	default:
		inv.Model = ""
		inv.ModelCode = nome
		inv.Errors = append(inv.Errors, "modelo de produto ausente ou invalido")
	}

	inv.BoardName = readFile("/sys/class/dmi/id/board_name")
	inv.BoardSerial = readFile("/sys/class/dmi/id/board_serial")

	prodSerial := readFile("/sys/class/dmi/id/product_serial")
	chassisSerial := readFile("/sys/class/dmi/id/chassis_serial")
	boardSerial := readFile("/sys/class/dmi/id/board_serial")
	productUUID := readFile("/sys/class/dmi/id/product_uuid")

	switch {
	case serialValido(prodSerial):
		inv.Serial = prodSerial
	case serialValido(chassisSerial):
		inv.Serial = chassisSerial
		inv.Errors = append(inv.Errors, "serial do produto invalido, usado chassis_serial")
	case serialValido(boardSerial):
		inv.Serial = boardSerial
		inv.Errors = append(inv.Errors, "serial do produto invalido, usado board_serial")
	default:
		inv.Serial = ""
		inv.Errors = append(inv.Errors, "serial ausente ou invalido (whitebox)")
	}

	if productUUID != "" {
		inv.Errors = append(inv.Errors, "product_uuid="+productUUID)
	}

	if raw := readFile("/sys/class/dmi/id/chassis_type"); raw != "" {
		if code, err := strconv.Atoi(raw); err == nil {
			inv.ChassisCode = code
			inv.ChassisType = chassisTypeName(code)
		}
	}

	inv.BIOSVendor = readFile("/sys/class/dmi/id/bios_vendor")
	inv.BIOSVersion = readFile("/sys/class/dmi/id/bios_version")
	inv.BIOSDate = readFile("/sys/class/dmi/id/bios_date")

	if _, err := os.Stat("/sys/firmware/efi"); err == nil {
		inv.FirmwareType = "UEFI"
	} else {
		inv.FirmwareType = "Legacy"
	}

	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "model name") {
				if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
					inv.CPU = strings.TrimSpace(parts[1])
				}
				break
			}
		}
	}

	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
						inv.RAMBytes = kb * 1024
					}
				}
				break
			}
		}
	}

	collectMemoryModules(&inv)
	collectDisks(&inv)
	collectMACs(&inv)

	return inv
}

func chassisTypeName(code int) string {
	switch code {
	case 3:
		return "Desktop"
	case 4:
		return "Low Profile Desktop"
	case 5:
		return "Pizza Box"
	case 6:
		return "Mini Tower"
	case 7:
		return "Tower"
	case 8:
		return "Portable"
	case 9:
		return "Laptop"
	case 10:
		return "Notebook"
	case 11:
		return "Hand Held"
	case 13:
		return "All in One"
	case 14:
		return "Sub Notebook"
	case 15:
		return "Space-saving"
	case 16:
		return "Lunch Box"
	case 17:
		return "Main Server Chassis"
	case 23:
		return "Rack Mount Chassis"
	case 30:
		return "Tablet"
	case 31:
		return "Convertible"
	case 32:
		return "Detachable"
	default:
		return fmt.Sprintf("Desconhecido (%d)", code)
	}
}

// collectDisks le /sys/block diretamente. Sem lsblk: o initramfs nao tem
// util-linux e o lsblk do busybox nao suporta -J.
func collectDisks(inv *Inventory) {
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		inv.Errors = append(inv.Errors, "sysfs /sys/block inacessivel: "+err.Error())
		return
	}

	bootDisk := strings.TrimSpace(os.Getenv("LOGITECNO_BOOT_DISK"))

	for _, e := range entries {
		name := e.Name()

		switch {
		case strings.HasPrefix(name, "loop"),
			strings.HasPrefix(name, "ram"),
			strings.HasPrefix(name, "zram"),
			strings.HasPrefix(name, "sr"),
			strings.HasPrefix(name, "dm-"),
			strings.HasPrefix(name, "md"):
			continue
		}
		if bootDisk != "" && name == bootDisk {
			continue
		}

		base := filepath.Join("/sys/block", name)

		// Pendrive e leitor de cartao ficam de fora do inventario.
		if readFile(filepath.Join(base, "removable")) == "1" {
			continue
		}

		setores := readEuint(filepath.Join(base, "size"))
		if setores == 0 {
			continue
		}

		modelo := primeiroValido(
			readFile(filepath.Join(base, "device", "model")),
			readFile(filepath.Join(base, "device", "name")),
			readFile(filepath.Join(base, "device", "vendor")),
		)

		serial := primeiroValido(
			readFile(filepath.Join(base, "device", "serial")),
			readFile(filepath.Join(base, "serial")),
		)
		if !valorValido(serial) {
			serial = ""
		}

		rotacional := readFile(filepath.Join(base, "queue", "rotational")) == "1"
		tipo := "HDD"
		if !rotacional {
			tipo = "SSD"
		}
		if strings.HasPrefix(name, "nvme") {
			tipo = "NVMe"
		}

		inv.Disks = append(inv.Disks, Disk{
			Name:       name,
			Model:      modelo,
			Serial:     serial,
			SizeBytes:  setores * 512,
			Type:       tipo,
			Rotational: rotacional,
			Transport:  detectarTransporte(base, name),
		})
	}

	if len(inv.Disks) == 0 {
		inv.Errors = append(inv.Errors, "nenhum disco interno detectado")
	}
}

func detectarTransporte(base, name string) string {
	if strings.HasPrefix(name, "nvme") {
		return "nvme"
	}
	alvo, err := filepath.EvalSymlinks(base)
	if err != nil {
		return ""
	}
	t := strings.ToLower(alvo)
	switch {
	case strings.Contains(t, "/usb"):
		return "usb"
	case strings.Contains(t, "/nvme"):
		return "nvme"
	case strings.Contains(t, "/ata"), strings.Contains(t, "/sata"):
		return "sata"
	case strings.Contains(t, "/virtio"):
		return "virtio"
	}
	return ""
}

func primeiroValido(campos ...string) string {
	for _, c := range campos {
		if valorValido(c) {
			return strings.TrimSpace(c)
		}
	}
	return ""
}

// collectMemoryModules usa dmidecode. O binario precisa existir no initramfs.
func collectMemoryModules(inv *Inventory) {
	out, err := exec.Command("dmidecode", "-t", "memory").Output()
	if err != nil {
		inv.Errors = append(inv.Errors, "dmidecode falhou: "+err.Error())
		return
	}

	linhas := strings.Split(string(out), "\n")

	// Type 16 informa o total de slots, mesmo os que o BIOS omite.
	slotsDeclarados := 0
	for _, line := range linhas {
		if strings.Contains(line, "Number Of Devices:") {
			if parts := strings.SplitN(line, ":", 2); len(parts) == 2 {
				if n, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil {
					slotsDeclarados = n
				}
			}
		}
	}

	var atual *MemoryModule
	contados := 0

	commit := func() {
		if atual != nil {
			inv.RAMModules = append(inv.RAMModules, *atual)
			atual = nil
		}
	}

	for _, line := range linhas {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "Memory Device") && !strings.Contains(line, "Array") {
			commit()
			atual = &MemoryModule{}
			contados++
			continue
		}
		if atual == nil {
			continue
		}

		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])

		switch key {
		case "Size":
			if !strings.Contains(val, "No Module") && val != "Unknown" {
				atual.SizeBytes = parseSizeToBytes(val)
			}
		case "Type":
			if val != "Unknown" && val != "" && val != "Other" {
				atual.Type = val
			}
		case "Speed", "Configured Memory Speed":
			if atual.SpeedMHz == 0 {
				if f := strings.Fields(val); len(f) > 0 {
					if mhz, err := strconv.Atoi(f[0]); err == nil {
						atual.SpeedMHz = mhz
					}
				}
			}
		case "Manufacturer":
			if valorValido(val) {
				atual.Manufacturer = val
			}
		case "Serial Number":
			if valorValido(val) {
				atual.Serial = val
			}
		case "Locator":
			if val != "" {
				atual.Slot = val
			}
		}
	}
	commit()

	total := contados
	if slotsDeclarados > total {
		total = slotsDeclarados
	}
	inv.RAMSlotsTotal = total

	ocupados := 0
	var soma uint64
	for _, m := range inv.RAMModules {
		if m.SizeBytes > 0 {
			ocupados++
			soma += m.SizeBytes
		}
	}
	inv.RAMSlotsFree = total - ocupados
	if inv.RAMSlotsFree < 0 {
		inv.RAMSlotsFree = 0
	}

	// MemTotal exclui memoria reservada pelo firmware.
	if soma > inv.RAMBytes {
		inv.RAMBytes = soma
	}

	if total == 0 {
		inv.Errors = append(inv.Errors, "dmidecode nao retornou slots de memoria")
	}
}

func parseSizeToBytes(s string) uint64 {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return 0
	}
	val, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return 0
	}
	switch strings.ToUpper(fields[1]) {
	case "KB":
		return val * 1024
	case "MB":
		return val * 1024 * 1024
	case "GB":
		return val * 1024 * 1024 * 1024
	case "TB":
		return val * 1024 * 1024 * 1024 * 1024
	}
	return 0
}

// collectMACs ignora interfaces virtuais: só aceita quem tem /device.
func collectMACs(inv *Inventory) {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		inv.Errors = append(inv.Errors, "sysfs /sys/class/net inacessivel")
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == "lo" {
			continue
		}
		if _, err := os.Stat(filepath.Join("/sys/class/net", name, "device")); err != nil {
			continue
		}
		mac := readFile(filepath.Join("/sys/class/net", name, "address"))
		if mac != "" && mac != "00:00:00:00:00:00" {
			inv.MACs = append(inv.MACs, mac)
		}
	}
	if len(inv.MACs) == 0 {
		inv.Errors = append(inv.Errors, "nenhuma interface de rede fisica detectada")
	}
}