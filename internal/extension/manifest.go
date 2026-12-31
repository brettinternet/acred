package extension

import "encoding/json"

// hostManifest is how a browser finds a native messaging host.
type hostManifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

// HostManifest is the content of the file HostName.json that lets a browser
// start the acred at path for the acred extension alone.
func HostManifest(path string) []byte {
	// Strings and a slice of them always encode.
	data, _ := json.MarshalIndent(hostManifest{
		Name:           HostName,
		Description:    "acred native messaging host",
		Path:           path,
		Type:           "stdio",
		AllowedOrigins: []string{Origin},
	}, "", "    ")
	return append(data, '\n')
}
