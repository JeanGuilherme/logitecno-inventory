package main

import (
	"encoding/json"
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

	Hostname     string `json:"hostname"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	BoardSerial  string `json:"board_serial"`
	BoardName    string `json:"board_name"`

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

	Disks []Disk   `json:"disks"`
	MACs  []string `json:"macs"`

	IDMSCM       string `json:"id_mscm,omitempty"`
	IDFornecedor string `json:"id_fornecedor,omitempty"`

	Network NetStatus `json:"network"`
	Errors  []string  `json:"errors,omitempty"`
}

// flexInt aceita 123, "123" e null. util-linux muda o tipo entre versoes.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt(v)
	return nil
}

// flexBool aceita true/false, "1"/"0" e 1/0. lsblk -J mudou isso no 2.39.
type flexBool bool

func (f *flexBool) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	switch strings.ToLower(s) {
	case "true", "1", "yes":
		*f = true
	default:
		*f = false
	}
	return nil
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

var serialLixo = map[string]bool{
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
	"0":                      true,
	"-":                      true,
}

func serialValido(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 3 {
		return false
	}
	if serialLixo[strings.ToLower(s)] {
		return false
	}
	// "Default string", "To Be Filled By O.E.M" e variantes
	low := strings.ToLower(s)
	for _, bad := range []string{"to be filled", "default string", "system serial", "not specified"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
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
	inv.Model = readFile("/sys/class/dmi/id/product_name")
	inv.BoardName = readFile("/sys/class/dmi/id/board_name")

	// Serial com fallback em cascata: e o campo que a MSCM usa como chave.
	prodSerial := readFile("/sys/class/dmi/id/product_serial")
	chassisSerial := readFile("/sys/class/dmi/id/chassis_serial")
	boardSerial := readFile("/sys/class/dmi/id/board_serial")
	productUUID := readFile("/sys/class/dmi/id/product_uuid")

	inv.BoardSerial = boardSerial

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

	chassisRaw := readFile("/sys/class/dmi/id/chassis_type")
	if chassisRaw != "" {
		if code, err := strconv.Atoi(chassisRaw); err == nil {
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
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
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

// collectDisks ignora o proprio pendrive de boot (LOGITECNO_BOOT_DISK, exportado
// pelo /init) e descarta discos de tamanho zero.
func collectDisks(inv *Inventory) {
	out, err := exec.Command(
		"lsblk", "-J", "-b", "-d",
		"-o", "NAME,MODEL,SERIAL,SIZE,ROTA,TYPE,TRAN",
	).Output()
	if err != nil {
		inv.Errors = append(inv.Errors, "lsblk indisponivel: "+err.Error())
		return
	}

	var parsed struct {
		Blockdevices []struct {
			Name   string   `json:"name"`
			Model  string   `json:"model"`
			Serial string   `json:"serial"`
			Size   flexInt  `json:"size"`
			Rota   flexBool `json:"rota"`
			Type   string   `json:"type"`
			Tran   string   `json:"tran"`
		} `json:"blockdevices"`
	}

	if err := json.Unmarshal(out, &parsed); err != nil {
		inv.Errors = append(inv.Errors, "lsblk parse: "+err.Error())
		return
	}

	bootDisk := strings.TrimSpace(os.Getenv("LOGITECNO_BOOT_DISK"))

	for _, d := range parsed.Blockdevices {
		if d.Type != "disk" {
			continue
		}
		if bootDisk != "" && d.Name == bootDisk {
			continue
		}
		size := int64(d.Size)
		if size <= 0 {
			continue
		}

		rota := bool(d.Rota)
		diskType := "HDD"
		if !rota {
			diskType = "SSD"
		}
		if strings.HasPrefix(d.Name, "nvme") {
			diskType = "NVMe"
		}

		inv.Disks = append(inv.Disks, Disk{
			Name:       d.Name,
			Model:      strings.TrimSpace(d.Model),
			Serial:     strings.TrimSpace(d.Serial),
			SizeBytes:  uint64(size),
			Type:       diskType,
			Rotational: rota,
			Transport:  strings.TrimSpace(d.Tran),
		})
	}

	if len(inv.Disks) == 0 {
		inv.Errors = append(inv.Errors, "nenhum disco interno detectado")
	}
}

// collectMemoryModules usa dmidecode. Se a soma dos modulos for maior que o
// MemTotal (que exclui memoria reservada), usa a soma.
func collectMemoryModules(inv *Inventory) {
	out, err := exec.Command("dmidecode", "-t", "memory").Output()
	if err != nil {
		inv.Errors = append(inv.Errors, "dmidecode indisponivel: "+err.Error())
		return
	}

	var current *MemoryModule
	slotsTotal := 0

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "Memory Device") && !strings.Contains(line, "Array") {
			if current != nil {
				inv.RAMModules = append(inv.RAMModules, *current)
			}
			current = &MemoryModule{}
			slotsTotal++
			continue
		}

		if current == nil {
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
				current.SizeBytes = parseSizeToBytes(val)
			}
		case "Type":
			if val != "Unknown" && val != "" && val != "Other" {
				current.Type = val
			}
		case "Speed":
			fields := strings.Fields(val)
			if len(fields) > 0 {
				if mhz, err := strconv.Atoi(fields[0]); err == nil {
					current.SpeedMHz = mhz
				}
			}
		case "Manufacturer":
			if val != "Unknown" && val != "" && val != "Not Specified" {
				current.Manufacturer = val
			}
		case "Serial Number":
			if val != "Unknown" && val != "" && val != "Not Specified" {
				current.Serial = val
			}
		case "Locator":
			if val != "" {
				current.Slot = val
			}
		}
	}

	if current != nil {
		inv.RAMModules = append(inv.RAMModules, *current)
	}

	inv.RAMSlotsTotal = slotsTotal
	occupied := 0
	var soma uint64
	for _, m := range inv.RAMModules {
		if m.SizeBytes > 0 {
			occupied++
			soma += m.SizeBytes
		}
	}
	inv.RAMSlotsFree = slotsTotal - occupied

	if soma > inv.RAMBytes {
		inv.RAMBytes = soma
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

// collectMACs ignora interfaces virtuais (sem /device no sysfs).
func collectMACs(inv *Inventory) {
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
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
}