package server

import "github.com/AviaryDevs/solovey-host/httpheader"

func SafeHeaders(headers []string, maxBytes int) []string {
	safe := make([]string, len(headers))
	for i, header := range headers {
		safe[i] = httpheader.Sanitize(header, maxBytes)
	}
	return safe
}
