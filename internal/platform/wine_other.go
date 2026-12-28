//go:build !darwin

package platform

// WineStatus identifies the active Windows runtime, even without a bundle version.
type WineStatus struct {
	Runtime   string `json:"runtime"`
	Required  bool   `json:"required"`
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
}

func Wine() WineStatus { return WineStatus{} }
