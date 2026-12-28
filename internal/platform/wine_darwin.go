//go:build darwin

package platform

import "typhon/internal/wine"

// WineStatus identifies the active Windows runtime, even without a bundle version.
type WineStatus struct {
	Runtime   string `json:"runtime"`
	Required  bool   `json:"required"`
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
}

func Wine() WineStatus {
	rt, err := wine.Detect()
	if err != nil {
		return WineStatus{Required: true}
	}
	name := "crossover"
	if rt.Wine != "" {
		name = "wine"
	}
	return WineStatus{Runtime: name, Required: true, Installed: true, Version: rt.Version}
}
