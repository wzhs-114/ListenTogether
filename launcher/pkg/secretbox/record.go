package secretbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

var ErrRecord = errors.New("凭证配置不是可读取的 JSON 对象")

// Fields names the credential slots in an on-disk JSON object. Protect never
// opens an envelope: even an unreadable one can be safely backed up verbatim.
// Unknown settings survive migration. An explicit logout can erase one slot.
type Fields []string

func (fields Fields) Protect(data []byte, erase string) ([]byte, bool, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') || !json.Valid(data) {
		return nil, false, ErrRecord
	}
	obj := make(map[string]json.RawMessage)
	changed := false
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, false, ErrRecord
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, false, ErrRecord
		}
		for _, field := range fields {
			if !strings.EqualFold(key, field) {
				continue
			}
			// Match encoding/json's case-insensitive, last-value-wins
			// semantics even if a hand-edited file repeats a secret key.
			key = field
			// Unmarshaling null into a Go string leaves a preceding
			// value intact; keep that behavior for repeated keys too.
			if previous, ok := obj[key]; ok && bytes.Equal(raw, []byte("null")) {
				raw = previous
				break
			}
			var value string
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, false, ErrRecord
			}
			if value != "" && (key == erase || !strings.HasPrefix(value, Prefix)) {
				if key == erase {
					value = ""
				} else {
					var err error
					if value, err = Seal(value); err != nil {
						return nil, false, err
					}
				}
				raw, _ = json.Marshal(value)
				changed = true
			}
			break
		}
		obj[key] = raw
	}
	if !changed {
		return data, false, nil
	}
	protected, err := json.MarshalIndent(obj, "", "  ")
	return protected, true, err
}
