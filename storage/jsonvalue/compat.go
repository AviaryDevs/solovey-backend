// Package jsonvalue keeps the Backend API for validating persisted JSON inputs.
package jsonvalue

import (
	"encoding/json"

	shared "github.com/AviaryDevs/solovey-host/jsonvalue"
)

const MaxStrictDepth = shared.MaxStrictDepth
const MaxStrictMembers = shared.MaxStrictMembers

func StrictObject(raw json.RawMessage) error { return shared.StrictObject(raw) }
func OptionalObject(label string, raw json.RawMessage) error {
	return shared.OptionalObject(label, raw)
}
func OptionalArray(label string, raw json.RawMessage) error { return shared.OptionalArray(label, raw) }
