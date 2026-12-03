package main

import (
	"os/exec"
	"strings"
)

// BIOSSecurity e o que o firmware expoe sobre senha.
// SMBIOS Type 24 (Hardware Security) e o UNICO local da especificacao que
// declara status de senha — e a maioria dos fabricantes nao popula.
// Por isso o campo manual e a fonte primaria, e isto e apenas sugestao.
type BIOSSecurity struct {
	AdminPass    string // enabled | disabled | not_implemented | unknown
	PowerPass    string
	KeyboardPass string
	Source       string // smbios_type24 | ausente
}

func lerBIOSSecurity() BIOSSecurity {
	s := BIOSSecurity{
		AdminPass:    "unknown",
		PowerPass:    "unknown",
		KeyboardPass: "unknown",
		Source:       "ausente",
	}

	out, err := exec.Command("dmidecode", "-t", "24").Output()
	if err != nil || len(out) == 0 {
		return s
	}

	texto := string(out)
	if !strings.Contains(strings.ToLower(texto), "password status") {
		return s
	}
	s.Source = "smbios_type24"

	for _, l := range strings.Split(texto, "\n") {
		v := strings.ToLower(strings.TrimSpace(l))
		switch {
		case strings.Contains(v, "administrator password status"):
			s.AdminPass = valorStatus(v)
		case strings.Contains(v, "power-on password status"):
			s.PowerPass = valorStatus(v)
		case strings.Contains(v, "keyboard password status"):
			s.KeyboardPass = valorStatus(v)
		}
	}
	return s
}

func valorStatus(linha string) string {
	_, v, ok := strings.Cut(linha, ":")
	if !ok {
		return "unknown"
	}
	v = strings.TrimSpace(v)
	v = strings.ReplaceAll(v, " ", "_")
	if v == "" {
		return "unknown"
	}
	return v
}