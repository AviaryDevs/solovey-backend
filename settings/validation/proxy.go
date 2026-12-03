package validation

import "github.com/AviaryDevs/solovey-backend/security/ssrf"

func ValidateProxyURLValue(value string, storedSecretMarker string) error {
	if value == "" || value == storedSecretMarker {
		return nil
	}
	return ssrf.ValidateProxyURL(value)
}
