package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// sendInventory envia o JSON com retry curto. Nao bloqueia por muito tempo:
// o dado ja esta no pendrive, o webhook e conveniencia.
func sendInventory(inv Inventory, url string) error {
	if url == "" {
		return fmt.Errorf("webhook nao configurado")
	}

	body, err := json.Marshal(inv)
	if err != nil {
		return fmt.Errorf("serializar: %w", err)
	}

	client := http.Client{Timeout: 8 * time.Second}
	var lastErr error

	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}

		req, err := http.NewRequest("POST", url, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("criar request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Schema-Version", schemaVersion)
		req.Header.Set("X-Machine-Serial", inv.Serial)

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("status %d", resp.StatusCode)
	}

	return lastErr
}